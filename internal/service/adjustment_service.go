package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/codercollo/taipan/internal/domain"
)

type ManualAdjustmentRequest struct {
	TenantID, Actor, Approver, Reason, IdempotencyKey string
	Entries                                           []domain.Entry
}

type ManualAdjustmentService struct {
	Ledger *LedgerService
	Audit  domain.AdjustmentAuditRepository
}

func (s *ManualAdjustmentService) Apply(ctx context.Context, req ManualAdjustmentRequest) (domain.Transaction, error) {
	if req.Actor == "" || req.Approver == "" || req.Actor == req.Approver {
		return domain.Transaction{}, errors.New("manual adjustment requires two distinct approvers")
	}
	if req.Reason == "" {
		return domain.Transaction{}, domain.ErrMissingReason
	}
	if req.IdempotencyKey == "" {
		return domain.Transaction{}, errors.New("manual adjustment idempotency key is required")
	}
	if s.Ledger == nil || s.Audit == nil {
		return domain.Transaction{}, errors.New("manual adjustment dependencies are not configured")
	}
	if err := domain.ValidatePosting(req.Entries); err != nil {
		return domain.Transaction{}, err
	}
	if err := s.Audit.RecordAdjustment(ctx, domain.AdjustmentAudit{TenantID: req.TenantID, Actor: req.Actor, Approver: req.Approver, Reason: req.Reason, IdempotencyKey: req.IdempotencyKey}); err != nil {
		return domain.Transaction{}, fmt.Errorf("record adjustment approval: %w", err)
	}
	return s.Ledger.Post(ctx, domain.Transaction{TenantID: req.TenantID, Kind: "adjustment", IdempotencyKey: req.IdempotencyKey, Reason: req.Reason, Entries: req.Entries})
}
