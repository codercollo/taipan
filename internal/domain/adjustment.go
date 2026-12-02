package domain

import "context"

type AdjustmentAudit struct {
	ID, TenantID, Actor, Approver string
	Reason, IdempotencyKey        string
}

type AdjustmentAuditRepository interface {
	RecordAdjustment(context.Context, AdjustmentAudit) error
}
