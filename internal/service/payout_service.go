package service

import (
	"context"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
	"time"
)

type PayoutService struct {
	repo             domain.PayoutRepository
	provider         domain.PaymentProvider
	ledger           *LedgerService
	outbox           domain.Outbox
	clock            func() time.Time
	creator, pending int64
}

func NewPayoutService(r domain.PayoutRepository, p domain.PaymentProvider, l *LedgerService, o domain.Outbox, now func() time.Time, creator, pending int64) *PayoutService {
	if now == nil {
		now = time.Now
	}
	return &PayoutService{repo: r, provider: p, ledger: l, outbox: o, clock: now, creator: creator, pending: pending}
}
func (s *PayoutService) Request(ctx context.Context, p domain.Payout) (domain.Payout, error) {
	if p.AmountMinor <= 0 || p.DestinationID == "" {
		return domain.Payout{}, fmt.Errorf("positive amount and destination are required")
	}
	p.Status = domain.PayoutRequested
	created, err := s.repo.Create(ctx, p)
	if err != nil {
		return p, err
	}
	hold, err := s.ledger.Post(ctx, domain.Transaction{TenantID: p.TenantID, Kind: "payout_hold", IdempotencyKey: "payout-hold:" + created.ID, Entries: []domain.Entry{{AccountID: s.creator, Direction: domain.Debit, Amount: p.AmountMinor, Currency: p.Currency}, {AccountID: s.pending, Direction: domain.Credit, Amount: p.AmountMinor, Currency: p.Currency}}})
	if err != nil {
		return created, err
	}
	if _, err = s.repo.SetStatus(ctx, created.ID, domain.PayoutHeld, hold.ID); err != nil {
		return created, err
	}
	ref, err := s.provider.Payout(ctx, domain.PayoutRequest{AmountMinor: p.AmountMinor, Currency: p.Currency, DestinationID: p.DestinationID})
	if err != nil {
		if _, holdErr := s.ledger.Storno(ctx, hold.ID, "payout-failed:"+created.ID, "payout provider rejected request"); holdErr != nil {
			return created, holdErr
		}
		_, _ = s.repo.SetStatus(ctx, created.ID, domain.PayoutFailed, hold.ID)
		return created, err
	}
	return s.repo.SetProviderReference(ctx, created.ID, ref)
}
func (s *PayoutService) Confirm(ctx context.Context, id string) (domain.Payout, error) {
	p, err := s.repo.ByID(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Status == domain.PayoutPaid || p.Status == domain.PayoutFailed {
		return p, nil
	}
	st, err := s.provider.Status(ctx, domain.ProviderReference{Reference: p.ProviderReference})
	if err != nil {
		return p, err
	}
	if st.Status != domain.PaymentSuccess && st.Status != domain.PaymentFailed {
		return p, nil
	}
	if st.AmountMinor != p.AmountMinor || st.Currency != p.Currency {
		return p, ErrAmountMismatch
	}
	if st.Status == domain.PaymentSuccess {
		txn, err := s.ledger.Post(ctx, domain.Transaction{TenantID: p.TenantID, Kind: "payout", IdempotencyKey: "payout-paid:" + p.ID, Entries: []domain.Entry{{AccountID: s.pending, Direction: domain.Debit, Amount: p.AmountMinor, Currency: p.Currency}, {AccountID: s.creator, Direction: domain.Credit, Amount: p.AmountMinor, Currency: p.Currency}}})
		if err != nil {
			return p, err
		}
		return s.repo.SetStatus(ctx, p.ID, domain.PayoutPaid, txn.ID)
	}
	storno, err := s.ledger.Storno(ctx, p.HoldTxnID, "payout-failed:"+p.ID, "payout provider failed")
	if err != nil {
		return p, err
	}
	return s.repo.SetStatus(ctx, p.ID, domain.PayoutFailed, storno.ID)
}
