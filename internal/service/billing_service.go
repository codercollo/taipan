package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

var (
	ErrPaymentNotFound = errors.New("payment not found")
	ErrAmountMismatch  = errors.New("provider amount does not match payment")
)

// BillingService owns the provider boundary. A callback never settles money by
// itself: Confirm calls Status first, then posts the ledger transaction.
type BillingService struct {
	payments domain.PaymentRepository
	provider domain.PaymentProvider
	ledger   *LedgerService
	outbox   domain.Outbox
	clock    func() time.Time
	accounts SettlementAccounts
	feeBPS   int64
	pricing  domain.PricingRepository
}

func (s *BillingService) WithPricingRepository(r domain.PricingRepository) *BillingService {
	s.pricing = r
	return s
}

type SettlementAccounts struct {
	Clearing, CreatorLiability, TaipanRevenue int64
}

func NewBillingService(payments domain.PaymentRepository, provider domain.PaymentProvider, ledger *LedgerService, outbox domain.Outbox, now func() time.Time, accounts SettlementAccounts, feeBPS int64) *BillingService {
	if now == nil {
		now = time.Now
	}
	return &BillingService{payments: payments, provider: provider, ledger: ledger, outbox: outbox, clock: now, accounts: accounts, feeBPS: feeBPS}
}

func (s *BillingService) Collect(ctx context.Context, payment domain.Payment, req domain.CollectRequest) (domain.Payment, error) {
	if payment.ExternalReference == "" {
		return domain.Payment{}, fmt.Errorf("external reference is required")
	}
	if req.AmountMinor <= 0 || req.Currency == "" {
		return domain.Payment{}, fmt.Errorf("positive amount and currency are required")
	}
	payment.AmountMinor, payment.Currency, payment.Status = req.AmountMinor, req.Currency, domain.PaymentQueued
	if req.Provider == "" {
		req.Provider = payment.Provider
	}
	if payment.PriceSnapshot == nil {
		payment.PriceSnapshot = map[string]any{"price_minor": req.AmountMinor, "currency": req.Currency, "fee_bps": s.feeBPS, "plan_id": ""}
	}
	// payments.provider_ref is non-null and unique; reserve a deterministic
	// placeholder until the provider returns its real reference.
	if payment.ProviderReference == "" {
		payment.ProviderReference = "pending:" + payment.ExternalReference
	}
	created, err := s.payments.Create(ctx, payment)
	if err != nil {
		return domain.Payment{}, err
	}
	if payment.CouponID != "" && s.pricing != nil {
		if _, err := s.pricing.RedeemCoupon(ctx, payment.CouponID, created.ID, payment.ViewerID, req.AmountMinor, s.clock().UTC()); err != nil {
			return created, err
		}
	}
	ref, err := s.provider.Collect(ctx, req)
	if err != nil {
		failed, settleErr := s.payments.Settle(ctx, created.ID, domain.PaymentFailed, "")
		if settleErr != nil {
			return created, fmt.Errorf("provider collect failed: %v; marking payment failed: %w", err, settleErr)
		}
		return failed, err
	}
	return s.payments.SetProviderReference(ctx, created.ID, ref)
}

func (s *BillingService) Confirm(ctx context.Context, event domain.PaymentEvent) (domain.Payment, error) {
	p, err := s.lookup(ctx, event)
	if err != nil {
		return domain.Payment{}, err
	}
	if p.Status == domain.PaymentSuccess || p.Status == domain.PaymentFailed {
		return p, nil
	}
	ref := domain.ProviderReference{Provider: p.Provider, Reference: p.ProviderReference, CheckoutRequestID: p.CheckoutRequestID}
	status, err := s.provider.Status(ctx, ref)
	if err != nil {
		return p, err
	}
	if status.AmountMinor != p.AmountMinor || status.Currency != p.Currency {
		return p, ErrAmountMismatch
	}
	if status.Status != domain.PaymentSuccess && status.Status != domain.PaymentFailed {
		return p, nil
	}
	if status.Status == domain.PaymentFailed {
		return s.payments.Settle(ctx, p.ID, domain.PaymentFailed, "")
	}
	if s.ledger == nil || s.accounts.Clearing == 0 || s.accounts.CreatorLiability == 0 {
		return p, fmt.Errorf("settlement ledger accounts are not configured")
	}
	fee := p.AmountMinor * s.feeBPS / 10000
	entries := []domain.Entry{{AccountID: s.accounts.Clearing, Direction: domain.Debit, Amount: p.AmountMinor, Currency: p.Currency}, {AccountID: s.accounts.CreatorLiability, Direction: domain.Credit, Amount: p.AmountMinor - fee, Currency: p.Currency}}
	if fee > 0 {
		if s.accounts.TaipanRevenue == 0 {
			return p, fmt.Errorf("revenue account is not configured")
		}
		entries = append(entries, domain.Entry{AccountID: s.accounts.TaipanRevenue, Direction: domain.Credit, Amount: fee, Currency: p.Currency})
	}
	txn, err := s.ledger.Post(ctx, domain.Transaction{TenantID: p.TenantID, Kind: "payment", IdempotencyKey: "payment:" + p.ID, CreatedAt: s.clock().UTC(), Entries: entries})
	if err != nil {
		return p, err
	}
	settled, err := s.payments.Settle(ctx, p.ID, domain.PaymentSuccess, txn.ID)
	if err != nil {
		return p, err
	}
	if s.outbox != nil {
		event := map[string]any{"payment_id": p.ID, "viewer_id": p.ViewerID, "ledger_txn_id": txn.ID}
		for _, key := range []string{"chat_id", "bot_id", "asset_id", "scope", "post_id"} {
			if value, ok := p.PriceSnapshot[key]; ok {
				event[key] = value
			}
		}
		if err := s.outbox.Publish(ctx, p.TenantID, "payment.settled", event); err != nil {
			return p, err
		}
	}
	return settled, nil
}

func (s *BillingService) Storno(ctx context.Context, paymentID, idempotencyKey, reason string) (domain.Payment, error) {
	p, err := s.payments.ByID(ctx, paymentID)
	if err != nil {
		return domain.Payment{}, err
	}
	if p.Status == domain.PaymentReversed {
		return p, nil
	}
	if p.LedgerTxnID == "" {
		return p, fmt.Errorf("payment has no settled ledger transaction")
	}
	txn, err := s.ledger.Storno(ctx, p.LedgerTxnID, idempotencyKey, reason)
	if err != nil {
		return p, err
	}
	reversed, err := s.payments.Reverse(ctx, p.ID, txn.ID)
	if err != nil {
		return p, err
	}
	if s.outbox != nil {
		if err := s.outbox.Publish(ctx, p.TenantID, "ledger.storno", map[string]any{"payment_id": p.ID, "viewer_id": p.ViewerID, "storno_txn_id": txn.ID, "reason": reason}); err != nil {
			return p, err
		}
	}
	return reversed, nil
}

func (s *BillingService) lookup(ctx context.Context, event domain.PaymentEvent) (domain.Payment, error) {
	if event.ExternalReference != "" {
		if p, err := s.payments.ByExternalReference(ctx, event.ExternalReference); err == nil {
			return p, nil
		}
	}
	if event.ProviderReference != "" {
		if p, err := s.payments.ByReference(ctx, event.ProviderReference); err == nil {
			return p, nil
		}
	}
	return domain.Payment{}, ErrPaymentNotFound
}
