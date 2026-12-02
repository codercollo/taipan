package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/codercollo/taipan/internal/domain"
)

type BotSessionRepo struct{ DB *sql.DB }

func (r BotSessionRepo) Get(ctx context.Context, botID string, chatID int64) (domain.BotSession, error) {
	var s domain.BotSession
	var payload []byte
	err := r.DB.QueryRowContext(ctx, `SELECT bot_id,chat_id,user_id,COALESCE(tenant_id::text,''),step,payload,updated_at FROM bot_sessions WHERE bot_id=$1 AND chat_id=$2`, botID, chatID).Scan(&s.BotID, &s.ChatID, &s.UserID, &s.TenantID, &s.Step, &payload, &s.UpdatedAt)
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(payload, &s.Payload); err != nil {
		return s, err
	}
	return s, nil
}

func (r BotSessionRepo) Upsert(ctx context.Context, s domain.BotSession) error {
	payload, err := json.Marshal(s.Payload)
	if err != nil {
		return err
	}
	_, err = r.DB.ExecContext(ctx, `INSERT INTO bot_sessions(bot_id,chat_id,user_id,tenant_id,step,payload,updated_at) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,COALESCE($7,now())) ON CONFLICT(bot_id,chat_id) DO UPDATE SET user_id=EXCLUDED.user_id,tenant_id=EXCLUDED.tenant_id,step=EXCLUDED.step,payload=EXCLUDED.payload,updated_at=EXCLUDED.updated_at`, s.BotID, s.ChatID, s.UserID, s.TenantID, s.Step, payload, s.UpdatedAt)
	return err
}

func (r BotSessionRepo) Clear(ctx context.Context, botID string, chatID int64) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM bot_sessions WHERE bot_id=$1 AND chat_id=$2`, botID, chatID)
	return err
}

var _ domain.BotSessionRepository = BotSessionRepo{}
