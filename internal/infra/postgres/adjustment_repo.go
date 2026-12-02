package postgres

import (
	"context"
	"database/sql"

	"github.com/codercollo/taipan/internal/domain"
)

type AdjustmentAuditRepo struct{ DB *sql.DB }

func (r AdjustmentAuditRepo) RecordAdjustment(ctx context.Context, a domain.AdjustmentAudit) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO admin_adjustment_audits(tenant_id,actor,approver,reason,idempotency_key) VALUES($1,$2,$3,$4,$5) ON CONFLICT(idempotency_key) DO NOTHING`, a.TenantID, a.Actor, a.Approver, a.Reason, a.IdempotencyKey)
	return err
}

var _ domain.AdjustmentAuditRepository = AdjustmentAuditRepo{}
