package service

import (
	"context"
	"fmt"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type LedgerService struct {
	repo  domain.LedgerRepository
	clock func() time.Time
}

func NewLedgerService(repo domain.LedgerRepository, now func() time.Time) *LedgerService {
	if now == nil {
		now = time.Now
	}
	return &LedgerService{repo: repo, clock: now}
}

func (s *LedgerService) Post(ctx context.Context, txn domain.Transaction) (domain.Transaction, error) {
	if txn.IdempotencyKey == "" {
		return domain.Transaction{}, fmt.Errorf("idempotency key is required")
	}
	if txn.CreatedAt.IsZero() {
		txn.CreatedAt = s.clock().UTC()
	}
	if err := domain.ValidatePosting(txn.Entries); err != nil {
		return domain.Transaction{}, err
	}
	return s.repo.Post(ctx, txn)
}

func (s *LedgerService) Storno(ctx context.Context, originalID, idempotencyKey, reason string) (domain.Transaction, error) {
	if originalID == "" || idempotencyKey == "" {
		return domain.Transaction{}, fmt.Errorf("original transaction and idempotency key are required")
	}
	if reason == "" {
		return domain.Transaction{}, domain.ErrMissingReason
	}
	original, err := s.repo.ByID(ctx, originalID)
	if err != nil {
		return domain.Transaction{}, err
	}
	return s.Post(ctx, domain.Transaction{
		TenantID:       original.TenantID,
		Kind:           "storno",
		IdempotencyKey: idempotencyKey,
		ReversesTxnID:  original.ID,
		Reason:         reason,
		Entries:        domain.MirrorEntries(original.Entries),
	})
}
