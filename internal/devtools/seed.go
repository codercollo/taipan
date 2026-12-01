//go:build devtools

package devtools

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type SeedConfig struct {
	Tenants int
	Viewers int
	Posts   int
}

func DefaultSeedConfig() SeedConfig {
	return SeedConfig{
		Tenants: 1,
		Viewers: 10,
		Posts:   5,
	}
}

const SeedTenantID = "00000000-0000-0000-0000-000000000001"

type SeedResult struct {
	TenantID, ViewerID                                    string
	ClearingAccountID, CreatorAccountID, RevenueAccountID int64
}

// Seed creates deterministic data for local development. It is safe to run
// repeatedly and deliberately uses fixed account IDs so the Compose env can
// point at them without another configuration step.
func Seed(ctx context.Context, db *sql.DB, cfg SeedConfig) (SeedResult, error) {
	if cfg.Tenants < 1 {
		cfg.Tenants = 1
	}
	if cfg.Viewers < 1 {
		cfg.Viewers = 1
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return SeedResult{}, err
	}
	defer tx.Rollback()
	planID := "00000000-0000-0000-0000-000000000010"
	if _, err = tx.ExecContext(ctx, `INSERT INTO plans(id,name,monthly_fee_minor,fee_bps,limits) VALUES($1,'Dev Pro',400000,400,'{"dev":true}') ON CONFLICT(id) DO NOTHING`, planID); err != nil {
		return SeedResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO tenants(id,name) VALUES($1,'Dev Creator') ON CONFLICT(id) DO NOTHING`, SeedTenantID); err != nil {
		return SeedResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO tenant_plans(tenant_id,plan_id,status,current_period_end) VALUES($1,$2,'active',$3) ON CONFLICT(tenant_id) DO NOTHING`, SeedTenantID, planID, time.Now().UTC().AddDate(0, 1, 0)); err != nil {
		return SeedResult{}, err
	}
	for i := 0; i < cfg.Viewers; i++ {
		id := fmt.Sprintf("00000000-0000-0000-0000-%012d", i+1)
		if _, err = tx.ExecContext(ctx, `INSERT INTO viewers(id,tenant_id,external_ref) VALUES($1,$2,$3) ON CONFLICT(id) DO NOTHING`, id, SeedTenantID, fmt.Sprintf("dev-viewer-%d", i+1)); err != nil {
			return SeedResult{}, err
		}
	}
	accounts := []struct {
		id    int64
		typ   string
		owner string
	}{{1001, "clearing", "payhero"}, {1002, "liability_creator", SeedTenantID}, {1003, "revenue_taipan", ""}, {1004, "liability_payout_pending", SeedTenantID}}
	for _, a := range accounts {
		if _, err = tx.ExecContext(ctx, `INSERT INTO accounts(id,tenant_id,type,owner_ref,currency) VALUES($1,$2,$3,$4,'KES') ON CONFLICT(id) DO NOTHING`, a.id, SeedTenantID, a.typ, a.owner); err != nil {
			return SeedResult{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `SELECT setval(pg_get_serial_sequence('accounts','id'),GREATEST((SELECT COALESCE(MAX(id),1) FROM accounts),1),true)`); err != nil {
		return SeedResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return SeedResult{}, err
	}
	return SeedResult{TenantID: SeedTenantID, ViewerID: "00000000-0000-0000-0000-000000000001", ClearingAccountID: 1001, CreatorAccountID: 1002, RevenueAccountID: 1003}, nil
}
