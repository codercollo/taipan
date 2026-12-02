package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/codercollo/taipan/internal/platform/logger"
	"github.com/codercollo/taipan/internal/transport/bot"
)

type OutboxConsumer struct {
	DB               *sql.DB
	Clock            func() time.Time
	EntitlementDays  int
	ResolveMessenger func(context.Context, string) (bot.Messenger, string, error)
}

func (c *OutboxConsumer) WithTelegramResolver(r func(context.Context, string) (bot.Messenger, string, error)) *OutboxConsumer {
	c.ResolveMessenger = r
	return c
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
	logger.FromContext(ctx).Info("outbox job claimed", "event_id", id, "topic", topic)
	if topic == "payment.settled" {
		var e struct {
			PaymentID string `json:"payment_id"`
			ViewerID  string `json:"viewer_id"`
			TenantID  string `json:"tenant_id"`
			Scope     string `json:"scope"`
			ChatID    int64  `json:"chat_id"`
			BotID     string `json:"bot_id"`
			AssetID   string `json:"asset_id"`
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
		var snapshot []byte
		_ = tx.QueryRowContext(ctx, `SELECT price_snapshot FROM payments WHERE id=$1`, e.PaymentID).Scan(&snapshot)
		var meta struct {
			ChatID  int64  `json:"chat_id"`
			BotID   string `json:"bot_id"`
			AssetID string `json:"asset_id"`
		}
		_ = json.Unmarshal(snapshot, &meta)
		if e.ChatID == 0 {
			e.ChatID = meta.ChatID
		}
		if e.BotID == "" {
			e.BotID = meta.BotID
		}
		if e.AssetID == "" {
			e.AssetID = meta.AssetID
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
	if topic == "payment.settled" {
		logger.FromContext(ctx).Info("payment entitlement granted", "event_id", id, "outcome", "entitlement_created")
		if err := c.deliverSettled(ctx, payload); err != nil {
			logger.FromContext(ctx).Warn("settled content delivery unavailable", "event_id", id, "error", err)
		}
	}
	logger.FromContext(ctx).Info("outbox job completed", "event_id", id, "topic", topic, "outcome", "success", slog.Bool("processed", true))
	return true, nil
}

func (c *OutboxConsumer) deliverSettled(ctx context.Context, payload []byte) error {
	if c.ResolveMessenger == nil {
		return nil
	}
	var event struct {
		PaymentID, ViewerID string
		ChatID              int64 `json:"chat_id"`
		BotID, AssetID      string
	}
	if err := json.Unmarshal(payload, &event); err != nil {
		return err
	}
	var snapshot []byte
	if err := c.DB.QueryRowContext(ctx, `SELECT price_snapshot FROM payments WHERE id=$1`, event.PaymentID).Scan(&snapshot); err != nil {
		return err
	}
	var meta struct {
		ChatID  int64  `json:"chat_id"`
		BotID   string `json:"bot_id"`
		AssetID string `json:"asset_id"`
	}
	_ = json.Unmarshal(snapshot, &meta)
	if event.ChatID == 0 {
		event.ChatID = meta.ChatID
	}
	if event.BotID == "" {
		event.BotID = meta.BotID
	}
	if event.AssetID == "" {
		event.AssetID = meta.AssetID
	}
	if event.ChatID == 0 || event.BotID == "" || event.AssetID == "" {
		return nil
	}
	var fileID, contentType string
	if err := c.DB.QueryRowContext(ctx, `SELECT COALESCE(telegram_file_id,''),content_type FROM assets WHERE id=$1`, event.AssetID).Scan(&fileID, &contentType); err != nil {
		return err
	}
	if fileID == "" {
		return nil
	}
	messenger, _, err := c.ResolveMessenger(ctx, event.BotID)
	if err != nil {
		return err
	}
	media, ok := messenger.(bot.MediaMessenger)
	if !ok {
		return fmt.Errorf("telegram messenger does not support media")
	}
	var sendErr error
	switch {
	case contentType == "image/jpeg" || contentType == "image/png":
		sendErr = media.SendPhoto(ctx, event.ChatID, fileID, "Unlocked content", nil, true)
	case len(contentType) >= 6 && contentType[:6] == "video/":
		sendErr = media.SendVideo(ctx, event.ChatID, fileID, "Unlocked content", nil, true)
	default:
		sendErr = media.SendDocument(ctx, event.ChatID, fileID, "Unlocked content", nil, true)
	}
	if sendErr != nil {
		return sendErr
	}
	var tenantID string
	if err := c.DB.QueryRowContext(ctx, `SELECT tenant_id::text FROM assets WHERE id=$1`, event.AssetID).Scan(&tenantID); err == nil {
		_, _ = c.DB.ExecContext(ctx, `INSERT INTO deliveries(tenant_id,viewer_id,asset_id,delivered_at) VALUES($1,$2,$3,$4)`, tenantID, event.ViewerID, event.AssetID, c.Clock().UTC())
	}
	return nil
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
