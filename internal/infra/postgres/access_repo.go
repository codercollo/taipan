package postgres

import (
	"context"
	"database/sql"
	"github.com/codercollo/taipan/internal/domain"
	"time"
)

type EntitlementRepo struct{ DB *sql.DB }

func (r EntitlementRepo) Active(ctx context.Context, tenantID, viewerID string, at time.Time) ([]domain.Entitlement, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id::text,tenant_id::text,viewer_id::text,scope,starts_at,expires_at,revoked_at FROM entitlements WHERE tenant_id=$1 AND viewer_id=$2 AND starts_at <= $3 AND expires_at > $3 AND revoked_at IS NULL ORDER BY expires_at`, tenantID, viewerID, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Entitlement
	for rows.Next() {
		var e domain.Entitlement
		if err := rows.Scan(&e.ID, &e.TenantID, &e.ViewerID, &e.Scope, &e.StartsAt, &e.ExpiresAt, &e.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r EntitlementRepo) CanView(ctx context.Context, tenantID, viewerID, scope string, at time.Time) (bool, error) {
	var ok bool
	query := `SELECT EXISTS (SELECT 1 FROM entitlements WHERE tenant_id=$1 AND viewer_id=$2 AND starts_at <= $3 AND expires_at > $3 AND revoked_at IS NULL AND ($4='' OR scope=$4 OR scope='subscription'))`
	err := r.DB.QueryRowContext(ctx, query, tenantID, viewerID, at, scope).Scan(&ok)
	return ok, err
}

func (r EntitlementRepo) Renew(ctx context.Context, tenantID, viewerID string, at time.Time, duration time.Duration) (domain.Entitlement, error) {
	var e domain.Entitlement
	seconds := int64(duration / time.Second)
	err := r.DB.QueryRowContext(ctx, `UPDATE entitlements SET expires_at=GREATEST(expires_at,$3) + ($4 * interval '1 second') WHERE id=(SELECT id FROM entitlements WHERE tenant_id=$1 AND viewer_id=$2 AND revoked_at IS NULL ORDER BY expires_at DESC LIMIT 1) RETURNING id::text,tenant_id::text,viewer_id::text,scope,starts_at,expires_at,revoked_at`, tenantID, viewerID, at, seconds).Scan(&e.ID, &e.TenantID, &e.ViewerID, &e.Scope, &e.StartsAt, &e.ExpiresAt, &e.RevokedAt)
	return e, err
}

var _ domain.EntitlementRepository = EntitlementRepo{}
