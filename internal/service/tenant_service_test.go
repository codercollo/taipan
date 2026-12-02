package service

import (
	"context"
	"github.com/codercollo/taipan/internal/domain"
	"testing"
	"time"
)

type planRepoMemory struct {
	plan    domain.Plan
	current domain.TenantPlan
}

func (m *planRepoMemory) ByID(context.Context, string) (domain.Plan, error) { return m.plan, nil }
func (m *planRepoMemory) List(context.Context, bool) ([]domain.Plan, error) {
	return []domain.Plan{m.plan}, nil
}
func (m *planRepoMemory) GetTenantPlan(context.Context, string) (domain.TenantPlan, error) {
	return m.current, nil
}
func (m *planRepoMemory) SetTenantPlan(_ context.Context, _ string, p domain.TenantPlan) error {
	m.current = p
	return nil
}

func TestTenantServiceSchedulesAndSuspends(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := &planRepoMemory{plan: domain.Plan{ID: "p1"}, current: domain.TenantPlan{PlanID: "p1", Status: domain.TenantPlanActive, CurrentPeriodEnd: now}}
	s := NewTenantService(r, nil, func() time.Time { return now }, SettlementAccounts{})
	p, err := s.Transition(context.Background(), "tenant")
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != domain.TenantPlanGrace {
		t.Fatalf("status=%s", p.Status)
	}
	now = now.Add(8 * 24 * time.Hour)
	suspended, err := s.IsSuspended(context.Background(), "tenant")
	if err != nil {
		t.Fatal(err)
	}
	if !suspended {
		t.Fatal("expected suspension")
	}
}
