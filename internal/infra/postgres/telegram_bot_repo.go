package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
)

type TelegramBotRepo struct{ DB *sql.DB }

func (r TelegramBotRepo) Resolve(ctx context.Context, id string) (domain.TelegramBot, error) {
	var b domain.TelegramBot
	err := r.DB.QueryRowContext(ctx, `SELECT id,tenant_id::text,owner_id FROM telegram_bots WHERE id=$1 AND disabled_at IS NULL`, id).Scan(&b.ID, &b.TenantID, &b.OwnerID)
	if err == sql.ErrNoRows {
		return b, fmt.Errorf("telegram bot is not registered")
	}
	return b, err
}

func (r TelegramBotRepo) Register(ctx context.Context, b domain.TelegramBot) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO telegram_bots(id,tenant_id,owner_id) VALUES($1,$2,$3) ON CONFLICT(id) DO UPDATE SET tenant_id=EXCLUDED.tenant_id,owner_id=EXCLUDED.owner_id,disabled_at=NULL`, b.ID, b.TenantID, b.OwnerID)
	return err
}
