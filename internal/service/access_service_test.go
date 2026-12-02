package service

import (
	"context"
	"github.com/codercollo/taipan/internal/domain"
	"testing"
	"time"
)

type accessRepoFake struct {
	entitlement domain.Entitlement
	scope       string
}

func (r *accessRepoFake) Active(context.Context, string, string, time.Time) ([]domain.Entitlement, error) {
	return []domain.Entitlement{r.entitlement}, nil
}
func (r *accessRepoFake) CanView(_ context.Context, _, _, scope string, _ time.Time) (bool, error) {
	r.scope = scope
	return scope == "" || scope == r.entitlement.Scope || r.entitlement.Scope == "subscription", nil
}
func (r *accessRepoFake) Renew(_ context.Context, _, _ string, at time.Time, d time.Duration) (domain.Entitlement, error) {
	if r.entitlement.ExpiresAt.Before(at) {
		r.entitlement.ExpiresAt = at
	}
	r.entitlement.ExpiresAt = r.entitlement.ExpiresAt.Add(d)
	return r.entitlement, nil
}
func TestAccessServiceScopeAndRenewal(t *testing.T) {
	now := time.Unix(100, 0)
	repo := &accessRepoFake{entitlement: domain.Entitlement{Scope: "tier:vip", ExpiresAt: now.Add(time.Hour)}}
	s := NewAccessService(repo, func() time.Time { return now })
	ok, err := s.CanViewScope(context.Background(), "t", "v", "tier:vip", now)
	if err != nil || !ok {
		t.Fatalf("allowed=%v err=%v", ok, err)
	}
	e, err := s.Renew(context.Background(), "t", "v", 24*time.Hour)
	if err != nil || !e.ExpiresAt.Equal(now.Add(25*time.Hour)) {
		t.Fatalf("entitlement=%+v err=%v", e, err)
	}
}
