package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type OutboxConsumer struct {
	DB              *sql.DB
	Clock           func() time.Time
	EntitlementDays int
}

func NewOutboxConsumer(db *sql.DB, clock func() time.Time) *OutboxConsumer {
	if clock == nil {
		clock = time.Now
	}
	return &OutboxConsumer{DB: db, Clock: clock, EntitlementDays: 30}
}

func (c *OutboxConsumer) ProcessOne(ctx context.Context) (bool, error) {
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id int64
	var topic string
	var payload []byte
	err = tx.QueryRowContext(ctx, `SELECT id,topic,payload FROM outbox WHERE processed_at IS NULL ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&id, &topic, &payload)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if topic == "payment.settled" {
		var e struct {
			PaymentID string `json:"payment_id"`
			ViewerID  string `json:"viewer_id"`
			TenantID  string `json:"tenant_id"`
			Scope     string `json:"scope"`
		}
		if err = json.Unmarshal(payload, &e); err != nil {
			return false, err
		}
		if e.PaymentID == "" || e.ViewerID == "" {
			return false, fmt.Errorf("payment.settled missing payment_id or viewer_id")
		}
		if e.Scope == "" {
			e.Scope = "subscription"
		}
		if e.TenantID == "" {
			err = tx.QueryRowContext(ctx, `SELECT tenant_id::text FROM payments WHERE id=$1`, e.PaymentID).Scan(&e.TenantID)
			if err != nil {
				return false, err
			}
		}
		starts := c.Clock().UTC()
		_, err = tx.ExecContext(ctx, `INSERT INTO entitlements(tenant_id,viewer_id,scope,starts_at,expires_at,source_payment_id) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(source_payment_id) DO NOTHING`, e.TenantID, e.ViewerID, e.Scope, starts, starts.AddDate(0, 0, c.EntitlementDays), e.PaymentID)
		if err != nil {
			return false, err
		}
	}
	if topic == "ledger.storno" {
		var e struct {
			PaymentID string `json:"payment_id"`
			Reason    string `json:"reason"`
		}
		if err = json.Unmarshal(payload, &e); err != nil {
			return false, err
		}
		if e.PaymentID == "" {
			return false, fmt.Errorf("ledger.storno missing payment_id")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE entitlements SET revoked_at=now(),revoke_reason=$1 WHERE source_payment_id=$2 AND revoked_at IS NULL`, e.Reason, e.PaymentID); err != nil {
			return false, err
		}
	}
	if topic != "payment.settled" && topic != "ledger.storno" {
		return false, fmt.Errorf("unsupported outbox topic %q", topic)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE outbox SET processed_at=now() WHERE id=$1`, id); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (c *OutboxConsumer) Run(ctx context.Context) error {
	for {
		processed, err := c.ProcessOne(ctx)
		if err != nil {
			return err
		}
		if processed {
			continue
		}
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
