package domain

import "time"

type Tenant struct {
	ID, Name, OwnerID string
	CreatedAt         time.Time
}

type PlanName string

const (
	PlanFree     PlanName = "Free"
	PlanTrial    PlanName = "Trial"
	PlanStarter  PlanName = "Starter"
	PlanPro      PlanName = "Pro"
	PlanBusiness PlanName = "Business"
)

type Plan struct {
	ID              string
	Name            PlanName
	MonthlyFeeMinor int64
	FeeBPS          int
	Limits          map[string]int64
	Active          bool
}

// DefaultPlans returns the public Trial/Starter/Pro/Business tiers.
func DefaultPlans() []Plan {
	return []Plan{
		{
			Name:            PlanTrial,
			MonthlyFeeMinor: 0,
			FeeBPS:          0,
			Limits:          map[string]int64{"posts": 3, "footer": 1, "custom_bot": 0, "coupons": 0, "tiers": 0, "instant_payout": 0},
			Active:          true,
		},
		{
			Name:            PlanStarter,
			MonthlyFeeMinor: 150000,
			FeeBPS:          800,
			Limits:          map[string]int64{"posts": 50, "footer": 1, "custom_bot": 0, "coupons": 1, "tiers": 0, "instant_payout": 0},
			Active:          true,
		},
		{
			Name:            PlanPro,
			MonthlyFeeMinor: 400000,
			FeeBPS:          400,
			Limits:          map[string]int64{"posts": 500, "footer": 0, "custom_bot": 1, "coupons": 1, "tiers": 1, "instant_payout": 1},
			Active:          true,
		},
		{
			Name:            PlanBusiness,
			MonthlyFeeMinor: 1000000,
			FeeBPS:          200,
			Limits:          map[string]int64{"posts": -1, "footer": 0, "custom_bot": 1, "coupons": 1, "tiers": 1, "instant_payout": 1},
			Active:          true,
		},
	}
}

func (p Plan) limitFlag(key string) bool {
	return p.Limits != nil && p.Limits[key] > 0
}

func (p Plan) HasFooter() bool {
	if p.Limits == nil {
		return false
	}
	v, ok := p.Limits["footer"]
	return ok && v > 0
}

func (p Plan) AllowsCustomBot() bool     { return p.limitFlag("custom_bot") }
func (p Plan) AllowsCoupons() bool       { return p.limitFlag("coupons") }
func (p Plan) AllowsTiers() bool         { return p.limitFlag("tiers") }
func (p Plan) AllowsInstantPayout() bool { return p.limitFlag("instant_payout") }

// PostLimit returns the maximum posts allowed for the plan (-1 means unlimited).
func (p Plan) PostLimit() int64 {
	if p.Limits == nil {
		return -1
	}
	v, ok := p.Limits["posts"]
	if !ok {
		return -1
	}
	return v
}

// MonthlyPlatformCostMinor computes the creator's total monthly cost to Taipan
// (flat monthly fee + transaction fee_bps on gross viewer sales).
func (p Plan) MonthlyPlatformCostMinor(monthlyGrossMinor int64) int64 {
	if monthlyGrossMinor <= 0 {
		return p.MonthlyFeeMinor
	}
	return p.MonthlyFeeMinor + (monthlyGrossMinor * int64(p.FeeBPS) / 10000)
}

type PlanCostProjection struct {
	Plan              Plan
	GrossMinor        int64
	ProviderFeeMinor  int64
	TaipanFeeMinor    int64
	MonthlyFeeMinor   int64
	TotalPlatformCost int64
	CreatorNetMinor   int64
}

// ProjectPlans returns per-plan net earnings and platform cost at a given monthly gross volume.
func ProjectPlans(plans []Plan, monthlyGrossMinor int64, providerFeeBPS int) ([]PlanCostProjection, error) {
	if len(plans) == 0 {
		plans = DefaultPlans()
	}
	out := make([]PlanCostProjection, 0, len(plans))
	for _, plan := range plans {
		preview, err := NetPayoutPreview(monthlyGrossMinor, providerFeeBPS, plan.FeeBPS)
		if err != nil {
			return nil, err
		}
		out = append(out, PlanCostProjection{
			Plan:              plan,
			GrossMinor:        monthlyGrossMinor,
			ProviderFeeMinor:  preview.ProviderFeeMinor,
			TaipanFeeMinor:    preview.TaipanFeeMinor,
			MonthlyFeeMinor:   plan.MonthlyFeeMinor,
			TotalPlatformCost: plan.MonthlyFeeMinor + preview.TaipanFeeMinor,
			CreatorNetMinor:   preview.NetMinor - plan.MonthlyFeeMinor,
		})
	}
	return out, nil
}

// BestPlanForVolume picks the active plan with the lowest total monthly cost to the creator.
func BestPlanForVolume(plans []Plan, monthlyGrossMinor int64) (Plan, int64) {
	if len(plans) == 0 {
		plans = DefaultPlans()
	}
	best := plans[0]
	bestCost := best.MonthlyPlatformCostMinor(monthlyGrossMinor)
	for _, p := range plans[1:] {
		if !p.Active {
			continue
		}
		if cost := p.MonthlyPlatformCostMinor(monthlyGrossMinor); cost < bestCost {
			best, bestCost = p, cost
		}
	}
	return best, bestCost
}

type TenantPlanStatus string

const (
	TenantPlanActive    TenantPlanStatus = "active"
	TenantPlanGrace     TenantPlanStatus = "grace"
	TenantPlanSuspended TenantPlanStatus = "suspended"
)

type TenantPlan struct {
	PlanID           string
	PendingPlanID    string
	Status           TenantPlanStatus
	CurrentPeriodEnd time.Time
	GraceUntil       time.Time
}

func (p TenantPlan) IsSuspended(now time.Time) bool {
	if p.Status == TenantPlanSuspended {
		return true
	}
	return p.Status == TenantPlanGrace && !p.GraceUntil.IsZero() && !now.Before(p.GraceUntil)
}

func (p TenantPlan) Transition(now time.Time) TenantPlan {
	if p.Status == TenantPlanSuspended {
		return p
	}
	if p.Status == TenantPlanActive && !p.CurrentPeriodEnd.IsZero() && !now.Before(p.CurrentPeriodEnd) {
		p.Status = TenantPlanGrace
		if p.GraceUntil.IsZero() {
			p.GraceUntil = now.Add(7 * 24 * time.Hour)
		}
	}
	if p.Status == TenantPlanGrace && !p.GraceUntil.IsZero() && !now.Before(p.GraceUntil) {
		p.Status = TenantPlanSuspended
	}
	return p
}

type SavingsComparison struct{ TaipanYearlyMinor, OnlyFansYearlyMinor, PatreonYearlyMinor, GumroadYearlyMinor int64 }

func CompareYearlyFees(monthlyFeeMinor int64) SavingsComparison {
	return SavingsComparison{
		TaipanYearlyMinor:   monthlyFeeMinor * 12,
		OnlyFansYearlyMinor: 0,
		PatreonYearlyMinor:  0,
		GumroadYearlyMinor:  0,
	}
}
