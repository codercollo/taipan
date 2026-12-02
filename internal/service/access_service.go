package service

import (
	"context"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
	"time"
)

// AccessService is the single entitlement decision point used by bot and HTTP
// adapters. Repositories perform the time-bounded, revoked_at-aware query.
type AccessService struct {
	repo domain.EntitlementRepository
	now  func() time.Time
}

func NewAccessService(repo domain.EntitlementRepository, now func() time.Time) *AccessService {
	if now == nil {
		now = time.Now
	}
	return &AccessService{repo: repo, now: now}
}

func (s *AccessService) CanView(ctx context.Context, tenantID, viewerID string, at time.Time) (bool, error) {
	return s.CanViewScope(ctx, tenantID, viewerID, "", at)
}

func (s *AccessService) CanViewScope(ctx context.Context, tenantID, viewerID, scope string, at time.Time) (bool, error) {
	if s == nil || s.repo == nil {
		return false, fmt.Errorf("access repository is unavailable")
	}
	if at.IsZero() {
		at = s.now().UTC()
	}
	return s.repo.CanView(ctx, tenantID, viewerID, scope, at)
}

func (s *AccessService) Active(ctx context.Context, tenantID, viewerID string) ([]domain.Entitlement, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("access repository is unavailable")
	}
	return s.repo.Active(ctx, tenantID, viewerID, s.now().UTC())
}

func (s *AccessService) Renew(ctx context.Context, tenantID, viewerID string, duration time.Duration) (domain.Entitlement, error) {
	if duration <= 0 {
		return domain.Entitlement{}, fmt.Errorf("renewal duration must be positive")
	}
	if s == nil || s.repo == nil {
		return domain.Entitlement{}, fmt.Errorf("access repository is unavailable")
	}
	return s.repo.Renew(ctx, tenantID, viewerID, s.now().UTC(), duration)
}

var _ EntitlementChecker = (*AccessService)(nil)
