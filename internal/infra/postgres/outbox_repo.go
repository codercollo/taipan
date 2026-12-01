package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
)

type OutboxRepo struct{ DB *sql.DB }

func (r OutboxRepo) Publish(ctx context.Context, tenantID, topic string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = r.DB.ExecContext(ctx, `INSERT INTO outbox(tenant_id,topic,payload) VALUES(NULLIF($1,'')::uuid,$2,$3::jsonb)`, tenantID, topic, raw)
	return err
}
