package domain

import (
	"testing"
	"time"
)

func TestDefaultPlansAndPlanLifecycle(t *testing.T) {
	plans := DefaultPlans()
	if len(plans) != 4 || plans[0].Name != PlanTrial || plans[2].FeeBPS != 400 {
		t.Fatalf("plans=%+v", plans)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := TenantPlan{Status: TenantPlanActive, CurrentPeriodEnd: now}
	p = p.Transition(now)
	if p.Status != TenantPlanGrace || p.GraceUntil != now.Add(7*24*time.Hour) {
		t.Fatalf("grace=%+v", p)
	}
	if !p.Transition(p.GraceUntil).IsSuspended(p.GraceUntil) || p.Transition(p.GraceUntil).Status != TenantPlanSuspended {
		t.Fatalf("suspended=%+v", p.Transition(p.GraceUntil))
	}
}

func TestCompareYearlyFees(t *testing.T) {
	if got := CompareYearlyFees(150000).TaipanYearlyMinor; got != 1800000 {
		t.Fatalf("yearly=%d", got)
	}
}
