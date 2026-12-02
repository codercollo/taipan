package service

import (
	"context"
	"fmt"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type TenantService struct {
	plans    domain.PlanRepository
	tenants  domain.TenantRepository
	ledger   *LedgerService
	clock    func() time.Time
	accounts SettlementAccounts
}

func (s *TenantService) WithTenantRepository(r domain.TenantRepository) *TenantService { s.tenants = r; return s }

func (s *TenantService) Onboard(ctx context.Context, ownerID, name string) (domain.Tenant, domain.TenantPlan, error) {
	if s.tenants == nil { return domain.Tenant{}, domain.TenantPlan{}, fmt.Errorf("tenant repository is not configured") }
	if ownerID == "" { return domain.Tenant{}, domain.TenantPlan{}, fmt.Errorf("owner is required") }
	if existing, err := s.tenants.ByOwner(ctx, ownerID); err == nil {
		plan, planErr := s.plans.GetTenantPlan(ctx, existing.ID)
		return existing, plan, planErr
	}
	if name == "" { name = "Taipan creator" }
	tenant, err := s.tenants.Create(ctx, domain.Tenant{Name: name, OwnerID: ownerID, CreatedAt: s.clock().UTC()})
	if err != nil { return domain.Tenant{}, domain.TenantPlan{}, err }
	plans, err := s.plans.List(ctx, true); if err != nil { return tenant, domain.TenantPlan{}, err }
	var trial domain.Plan
	for _, candidate := range plans { if candidate.Name == domain.PlanTrial { trial = candidate; break } }
	if trial.ID == "" { return tenant, domain.TenantPlan{}, fmt.Errorf("trial plan is not configured") }
	plan, err := s.Subscribe(ctx, tenant.ID, trial.ID, s.clock().UTC().Add(7*24*time.Hour))
	return tenant, plan, err
}

func NewTenantService(plans domain.PlanRepository, ledger *LedgerService, now func() time.Time, accounts SettlementAccounts) *TenantService {
	if now == nil {
		now = time.Now
	}
	return &TenantService{plans: plans, ledger: ledger, clock: now, accounts: accounts}
}
func (s *TenantService) Subscribe(ctx context.Context, tenantID, planID string, paidUntil time.Time) (domain.TenantPlan, error) {
	if tenantID == "" || planID == "" {
		return domain.TenantPlan{}, fmt.Errorf("tenant and plan are required")
	}
	if _, err := s.plans.ByID(ctx, planID); err != nil {
		return domain.TenantPlan{}, err
	}
	p := domain.TenantPlan{PlanID: planID, Status: domain.TenantPlanActive, CurrentPeriodEnd: paidUntil}
	if err := s.plans.SetTenantPlan(ctx, tenantID, p); err != nil {
		return domain.TenantPlan{}, err
	}
	return p, nil
}
func (s *TenantService) SchedulePlanChange(ctx context.Context, tenantID, planID string) (domain.TenantPlan, error) {
	p, err := s.plans.GetTenantPlan(ctx, tenantID)
	if err != nil {
		return p, err
	}
	if _, err = s.plans.ByID(ctx, planID); err != nil {
		return p, err
	}
	p.PendingPlanID = planID
	err = s.plans.SetTenantPlan(ctx, tenantID, p)
	return p, err
}
func (s *TenantService) Transition(ctx context.Context, tenantID string) (domain.TenantPlan, error) {
	p, err := s.plans.GetTenantPlan(ctx, tenantID)
	if err != nil {
		return p, err
	}
	now := s.clock().UTC()
	next := p.Transition(now)
	if next.PendingPlanID != "" && !p.CurrentPeriodEnd.IsZero() && !now.Before(p.CurrentPeriodEnd) {
		next.PlanID, next.PendingPlanID = next.PendingPlanID, ""
	}
	if next != p {
		err = s.plans.SetTenantPlan(ctx, tenantID, next)
	}
	return next, err
}
func (s *TenantService) IsSuspended(ctx context.Context, tenantID string) (bool, error) {
	p, err := s.Transition(ctx, tenantID)
	if err != nil {
		return false, err
	}
	return p.IsSuspended(s.clock().UTC()), nil
}
func (s *TenantService) RecordSubscriptionPayment(ctx context.Context, tenantID, currency string, amount int64, key string) (domain.Transaction, error) {
	if s.ledger == nil || s.accounts.Clearing == 0 || s.accounts.TaipanRevenue == 0 {
		return domain.Transaction{}, fmt.Errorf("subscription ledger accounts are not configured")
	}
	return s.ledger.Post(ctx, domain.Transaction{TenantID: tenantID, Kind: "revenue:taipan_subscription", IdempotencyKey: key, CreatedAt: s.clock().UTC(), Entries: []domain.Entry{{AccountID: s.accounts.Clearing, Direction: domain.Debit, Amount: amount, Currency: currency}, {AccountID: s.accounts.TaipanRevenue, Direction: domain.Credit, Amount: amount, Currency: currency}}})
}
