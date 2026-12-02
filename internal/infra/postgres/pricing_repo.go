package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type PlanRepo struct{ DB *sql.DB }

func (r PlanRepo) ByID(ctx context.Context, id string) (domain.Plan, error) {
	var p domain.Plan
	var name string
	var limits []byte
	err := r.DB.QueryRowContext(ctx, `SELECT id::text,name,monthly_fee_minor,fee_bps,limits,active FROM plans WHERE id=$1`, id).Scan(&p.ID, &name, &p.MonthlyFeeMinor, &p.FeeBPS, &limits, &p.Active)
	p.Name = domain.PlanName(name)
	if err != nil {
		return p, err
	}
	_ = json.Unmarshal(limits, &p.Limits)
	return p, nil
}
func (r PlanRepo) List(ctx context.Context, active bool) ([]domain.Plan, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id::text,name,monthly_fee_minor,fee_bps,limits,active FROM plans WHERE active=$1 ORDER BY monthly_fee_minor`, active)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Plan
	for rows.Next() {
		var p domain.Plan
		var n string
		var b []byte
		if err := rows.Scan(&p.ID, &n, &p.MonthlyFeeMinor, &p.FeeBPS, &b, &p.Active); err != nil {
			return nil, err
		}
		p.Name = domain.PlanName(n)
		_ = json.Unmarshal(b, &p.Limits)
		out = append(out, p)
	}
	return out, rows.Err()
}
func (r PlanRepo) GetTenantPlan(ctx context.Context, tenant string) (domain.TenantPlan, error) {
	var p domain.TenantPlan
	var status string
	var pending sql.NullString
	var end, grace sql.NullTime
	err := r.DB.QueryRowContext(ctx, `SELECT plan_id::text,COALESCE(pending_plan_id::text,''),status,current_period_end,grace_until FROM tenant_plans WHERE tenant_id=$1`, tenant).Scan(&p.PlanID, &pending, &status, &end, &grace)
	p.PendingPlanID = pending.String
	p.Status = domain.TenantPlanStatus(status)
	p.CurrentPeriodEnd = end.Time
	p.GraceUntil = grace.Time
	return p, err
}
func (r PlanRepo) SetTenantPlan(ctx context.Context, tenant string, p domain.TenantPlan) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO tenant_plans(tenant_id,plan_id,pending_plan_id,status,current_period_end,grace_until) VALUES($1,$2,NULLIF($3,'')::uuid,$4,NULLIF($5,'0001-01-01 00:00:00+00 BC'),NULLIF($6,'0001-01-01 00:00:00+00 BC')) ON CONFLICT(tenant_id) DO UPDATE SET plan_id=EXCLUDED.plan_id,pending_plan_id=EXCLUDED.pending_plan_id,status=EXCLUDED.status,current_period_end=EXCLUDED.current_period_end,grace_until=EXCLUDED.grace_until`, tenant, p.PlanID, p.PendingPlanID, p.Status, p.CurrentPeriodEnd, p.GraceUntil)
	return err
}

type PricingRepo struct{ DB *sql.DB }

func (r PricingRepo) CreatePricePlan(ctx context.Context, p domain.PricePlan) (domain.PricePlan, error) {
	err := r.DB.QueryRowContext(ctx, `INSERT INTO price_plans(tenant_id,name,kind,price_minor,currency,duration_days,scope,active) VALUES($1,$2,$3,$4,$5,NULLIF($6,0),$7,$8) RETURNING id::text`, p.TenantID, p.Name, p.Kind, p.PriceMinor, p.Currency, p.DurationDays, p.Scope, p.Active).Scan(&p.ID)
	return p, err
}
func (r PricingRepo) UpdatePricePlan(ctx context.Context, p domain.PricePlan) (domain.PricePlan, error) {
	_, err := r.DB.ExecContext(ctx, `UPDATE price_plans SET name=$2,price_minor=$3,currency=$4,duration_days=NULLIF($5,0),scope=$6,active=$7 WHERE id=$1 AND tenant_id=$8`, p.ID, p.Name, p.PriceMinor, p.Currency, p.DurationDays, p.Scope, p.Active, p.TenantID)
	return p, err
}
func (r PricingRepo) ListPricePlans(ctx context.Context, tenant string) ([]domain.PricePlan, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id::text,name,kind,price_minor,currency,duration_days,scope,active FROM price_plans WHERE tenant_id=$1 AND active ORDER BY created_at`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PricePlan
	for rows.Next() {
		var p domain.PricePlan
		var days sql.NullInt64
		if err := rows.Scan(&p.ID, &p.Name, &p.Kind, &p.PriceMinor, &p.Currency, &days, &p.Scope, &p.Active); err != nil {
			return nil, err
		}
		p.TenantID = tenant
		p.DurationDays = days.Int64
		out = append(out, p)
	}
	return out, rows.Err()
}
func (r PricingRepo) CreateCoupon(ctx context.Context, tenant string, c domain.Coupon) (string, error) {
	var id string
	err := r.DB.QueryRowContext(ctx, `INSERT INTO coupons(tenant_id,code,kind,value,max_uses,expires_at) VALUES($1,$2,$3,$4,$5,NULLIF($6,'0001-01-01 00:00:00+00 BC')) RETURNING id::text`, tenant, c.Code, c.Kind, c.Value, c.MaxUses, c.ExpiresAt).Scan(&id)
	return id, err
}
func (r PricingRepo) RedeemCoupon(ctx context.Context, couponID, paymentID, viewerID string, price int64, now time.Time) (domain.Coupon, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return domain.Coupon{}, err
	}
	defer tx.Rollback()
	var c domain.Coupon
	var exp sql.NullTime
	err = tx.QueryRowContext(ctx, `UPDATE coupons SET used_count=used_count+1 WHERE id=$1 AND used_count<max_uses AND (expires_at IS NULL OR expires_at>$2) RETURNING id::text,tenant_id::text,code,kind,value,max_uses,used_count,expires_at`, couponID, now).Scan(&c.ID, &c.TenantID, &c.Code, &c.Kind, &c.Value, &c.MaxUses, &c.UsedCount, &exp)
	if err != nil {
		return domain.Coupon{}, fmt.Errorf("coupon unavailable: %w", err)
	}
	c.ExpiresAt = exp.Time
	if _, err = tx.ExecContext(ctx, `INSERT INTO coupon_redemptions(coupon_id,payment_id,viewer_id) VALUES($1,$2,NULLIF($3,'')::uuid)`, couponID, paymentID, viewerID); err != nil {
		return domain.Coupon{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Coupon{}, err
	}
	return c, nil
}
func (r PricingRepo) AuditPriceChange(ctx context.Context, tenant, actor, entity string, before, after any) error {
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	_, err := r.DB.ExecContext(ctx, `INSERT INTO price_audit(tenant_id,actor,entity,before,after) VALUES($1,$2,$3,$4,$5)`, tenant, actor, entity, b, a)
	return err
}
func (r PricingRepo) CreatePost(ctx context.Context, p domain.Post) (domain.Post, error) {
	err := r.DB.QueryRowContext(ctx, `INSERT INTO posts(tenant_id,asset_id,caption,access_type,price_minor,tier_id,position) VALUES($1,NULLIF($2,'')::uuid,$3,$4,$5,$6,$7) RETURNING id::text`, p.TenantID, p.AssetID, p.Caption, p.AccessType, p.PriceMinor, p.TierID, p.Position).Scan(&p.ID)
	return p, err
}
func (r PricingRepo) UpdatePostAccess(ctx context.Context, id, tenant string, a domain.AccessType, price *int64, tier *string) (domain.Post, error) {
	var p domain.Post
	err := r.DB.QueryRowContext(ctx, `UPDATE posts SET access_type=$3,price_minor=$4,tier_id=$5 WHERE id=$1 AND tenant_id=$2 RETURNING id::text,tenant_id::text,COALESCE(asset_id::text,''),caption,access_type,price_minor,COALESCE(tier_id,''),position`, id, tenant, a, price, tier).Scan(&p.ID, &p.TenantID, &p.AssetID, &p.Caption, &p.AccessType, &p.PriceMinor, &p.TierID, &p.Position)
	return p, err
}
func (r PricingRepo) RecordDelivery(ctx context.Context, d domain.Delivery) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO deliveries(tenant_id,viewer_id,asset_id,delivered_at) VALUES($1,$2,$3,$4)`, d.TenantID, d.ViewerID, d.AssetID, d.DeliveredAt)
	return err
}

var _ domain.PlanRepository = PlanRepo{}
var _ domain.PricingRepository = PricingRepo{}
