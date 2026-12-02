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
	err := r.DB.QueryRowContext(ctx, `SELECT b.id,b.tenant_id::text,b.owner_id FROM telegram_bots b LEFT JOIN tenant_plans tp ON tp.tenant_id=b.tenant_id WHERE b.id=$1 AND b.disabled_at IS NULL AND (tp.tenant_id IS NULL OR tp.status NOT IN ('suspended') AND NOT (tp.status='grace' AND tp.grace_until IS NOT NULL AND tp.grace_until<=now()))`, id).Scan(&b.ID, &b.TenantID, &b.OwnerID)
	if err == sql.ErrNoRows {
		return b, fmt.Errorf("telegram bot is not registered")
	}
	return b, err
}

func (r TelegramBotRepo) ResolveCredentials(ctx context.Context, id string) (domain.TelegramBotCredentials, error) {
	var c domain.TelegramBotCredentials
	err := r.DB.QueryRowContext(ctx, `SELECT b.id,b.tenant_id::text,b.owner_id,b.encrypted_token,b.webhook_secret FROM telegram_bots b LEFT JOIN tenant_plans tp ON tp.tenant_id=b.tenant_id WHERE b.id=$1 AND b.disabled_at IS NULL AND (tp.tenant_id IS NULL OR tp.status NOT IN ('suspended') AND NOT (tp.status='grace' AND tp.grace_until IS NOT NULL AND tp.grace_until<=now()))`, id).Scan(&c.Bot.ID, &c.Bot.TenantID, &c.Bot.OwnerID, &c.EncryptedToken, &c.WebhookSecret)
	if err == sql.ErrNoRows {
		return c, fmt.Errorf("telegram bot is disabled, suspended, or not registered")
	}
	return c, err
}

func (r TelegramBotRepo) Register(ctx context.Context, b domain.TelegramBot) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO telegram_bots(id,tenant_id,owner_id) VALUES($1,$2,$3) ON CONFLICT(id) DO UPDATE SET tenant_id=EXCLUDED.tenant_id,owner_id=EXCLUDED.owner_id,disabled_at=NULL`, b.ID, b.TenantID, b.OwnerID)
	return err
}

func (r TelegramBotRepo) RegisterCredentials(ctx context.Context, b domain.TelegramBot, encrypted []byte, secret string) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO telegram_bots(id,tenant_id,owner_id,encrypted_token,webhook_secret) VALUES($1,$2,$3,$4,$5) ON CONFLICT(id) DO UPDATE SET tenant_id=EXCLUDED.tenant_id,owner_id=EXCLUDED.owner_id,encrypted_token=EXCLUDED.encrypted_token,webhook_secret=EXCLUDED.webhook_secret,disabled_at=NULL`, b.ID, b.TenantID, b.OwnerID, encrypted, secret)
	return err
}
