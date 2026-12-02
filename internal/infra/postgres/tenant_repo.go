package postgres

import (
	"context"
	"database/sql"
	"github.com/codercollo/taipan/internal/domain"
)

type TenantRepo struct{ DB *sql.DB }

func (r TenantRepo) Create(ctx context.Context, t domain.Tenant) (domain.Tenant, error) {
	err := r.DB.QueryRowContext(ctx, `INSERT INTO tenants(name) VALUES($1) RETURNING id::text,created_at`, t.Name).Scan(&t.ID, &t.CreatedAt)
	if err != nil {
		return t, err
	}
	_, err = r.DB.ExecContext(ctx, `INSERT INTO tenant_members(tenant_id,owner_id) VALUES($1,$2)`, t.ID, t.OwnerID)
	return t, err
}
func (r TenantRepo) ByOwner(ctx context.Context, ownerID string) (domain.Tenant, error) {
	var t domain.Tenant
	err := r.DB.QueryRowContext(ctx, `SELECT t.id::text,t.name,m.owner_id,t.created_at FROM tenants t JOIN tenant_members m ON m.tenant_id=t.id WHERE m.owner_id=$1`, ownerID).Scan(&t.ID, &t.Name, &t.OwnerID, &t.CreatedAt)
	return t, err
}

var _ domain.TenantRepository = TenantRepo{}
