package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/platform"
	"github.com/codercollo/taipan/internal/platform/logger"
	"github.com/codercollo/taipan/internal/service"
)

type ProviderResolver interface {
	Resolve(string) (domain.PaymentProvider, error)
}

type Jobs struct {
	DB        *sql.DB
	Clock     platform.Clock
	Providers ProviderResolver
	Ledger    *service.LedgerService
	Blobs     domain.BlobStore
}

func (j *Jobs) LedgerCheckpoint(ctx context.Context) error {
	return CreateLedgerCheckpoint(ctx, j.DB, j.now)
}

func (j *Jobs) now() time.Time {
	if j.Clock == nil {
		return time.Now().UTC()
	}
	return j.Clock.Now().UTC()
}

func (j *Jobs) Reconcile(ctx context.Context) error {
	rows, err := j.DB.QueryContext(ctx, `SELECT id::text,provider,provider_ref,amount_minor,currency FROM payments WHERE status IN ('QUEUED','PENDING') AND provider_ref NOT LIKE 'pending:%'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, providerName, reference, currency string
		var amount int64
		if err := rows.Scan(&id, &providerName, &reference, &amount, &currency); err != nil {
			return err
		}
		provider, err := j.Providers.Resolve(providerName)
		if err != nil {
			logger.FromContext(ctx).Error("reconciliation provider unavailable", "payment_id", id, "error", err)
			continue
		}
		status, err := provider.Status(ctx, domain.ProviderReference{Provider: providerName, Reference: reference})
		if err != nil {
			logger.FromContext(ctx).Error("payment reconciliation failed", "payment_id", id, "error", err)
			continue
		}
		if status.AmountMinor != amount || status.Currency != currency {
			logger.FromContext(ctx).Error("payment reconciliation anomaly", "payment_id", id, "expected_amount", amount, "actual_amount", status.AmountMinor, "expected_currency", currency, "actual_currency", status.Currency)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var anomalies int
	err = j.DB.QueryRowContext(ctx, `SELECT count(*) FROM account_balances b LEFT JOIN (SELECT account_id,COALESCE(SUM(CASE WHEN direction='D' THEN amount_minor ELSE -amount_minor END),0) balance FROM ledger_entries GROUP BY account_id) e ON e.account_id=b.account_id WHERE b.balance_minor <> COALESCE(e.balance,0)`).Scan(&anomalies)
	if err != nil {
		return err
	}
	if anomalies > 0 {
		logger.FromContext(ctx).Error("ledger balance reconciliation anomaly", "accounts", anomalies)
	}
	return nil
}

func (j *Jobs) RenewalReminders(ctx context.Context) error {
	cutoff := j.now().Add(24 * time.Hour)
	tx, err := j.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT e.id::text,e.tenant_id::text,e.viewer_id::text,e.expires_at FROM entitlements e WHERE e.revoked_at IS NULL AND e.reminder_enabled AND e.reminder_sent_at IS NULL AND e.expires_at > $1 AND e.expires_at <= $2 FOR UPDATE SKIP LOCKED`, j.now(), cutoff)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var entitlementID, tenantID, viewerID string
		var expires time.Time
		if err := rows.Scan(&entitlementID, &tenantID, &viewerID, &expires); err != nil {
			return err
		}
		payload := map[string]any{"entitlement_id": entitlementID, "viewer_id": viewerID, "expires_at": expires}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO outbox(tenant_id,topic,payload) VALUES($1,'entitlement.renewal_reminder',$2)`, tenantID, raw); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE entitlements SET reminder_sent_at=$2 WHERE id=$1 AND reminder_sent_at IS NULL`, entitlementID, j.now()); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func (j *Jobs) ReferralCredits(ctx context.Context) error {
	if j.Ledger == nil {
		return fmt.Errorf("referral ledger is not configured")
	}
	rows, err := j.DB.QueryContext(ctx, `SELECT id::text,tenant_id::text,referrer_account_id,referred_account_id,payment_id::text,amount_minor,currency FROM referral_rewards WHERE credited_at IS NULL ORDER BY created_at FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, tenantID, paymentID, currency string
		var referrer, referred, amount int64
		if err := rows.Scan(&id, &tenantID, &referrer, &referred, &paymentID, &amount, &currency); err != nil {
			return err
		}
		if _, err := j.Ledger.Post(ctx, domain.Transaction{TenantID: tenantID, Kind: "referral_credit", IdempotencyKey: "referral_credit:" + paymentID, CreatedAt: j.now(), Entries: []domain.Entry{{AccountID: referrer, Direction: domain.Debit, Amount: amount, Currency: currency}, {AccountID: referred, Direction: domain.Credit, Amount: amount, Currency: currency}}}); err != nil {
			return err
		}
		if _, err := j.DB.ExecContext(ctx, `UPDATE referral_rewards SET credited_at=$2 WHERE id=$1 AND credited_at IS NULL`, id, j.now()); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (j *Jobs) PurgeLapsedArchives(ctx context.Context) error {
	if j.Blobs == nil {
		return fmt.Errorf("archive blob store is not configured")
	}
	cutoff := j.now().Add(-30 * 24 * time.Hour)
	rows, err := j.DB.QueryContext(ctx, `SELECT a.id::text,a.object_key FROM assets a JOIN tenant_plans tp ON tp.tenant_id=a.tenant_id WHERE tp.status='suspended' AND tp.grace_until IS NOT NULL AND tp.grace_until <= $1 AND a.object_key <> ''`, cutoff)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var assetID, key string
		if err := rows.Scan(&assetID, &key); err != nil {
			return err
		}
		if err := j.Blobs.Delete(ctx, key); err != nil {
			return err
		}
		if _, err := j.DB.ExecContext(ctx, `UPDATE assets SET object_key='' WHERE id=$1 AND object_key=$2`, assetID, key); err != nil {
			return err
		}
		logger.FromContext(ctx).Info("lapsed archive purged", "asset_id", assetID, "object_key", key, "metadata_retained", true)
	}
	return rows.Err()
}
