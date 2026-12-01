package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type LedgerRepo struct{ DB *sql.DB }

func (r LedgerRepo) Post(ctx context.Context, input domain.Transaction) (domain.Transaction, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return domain.Transaction{}, err
	}
	defer tx.Rollback()
	if err = WithTenant(ctx, tx, input.TenantID); err != nil {
		return domain.Transaction{}, err
	}
	var existing domain.Transaction
	err = tx.QueryRowContext(ctx, `SELECT id::text,tenant_id::text,kind,idempotency_key,COALESCE(reverses_txn_id::text,''),reason,created_at FROM ledger_transactions WHERE idempotency_key=$1`, input.IdempotencyKey).Scan(&existing.ID, &existing.TenantID, &existing.Kind, &existing.IdempotencyKey, &existing.ReversesTxnID, &existing.Reason, &existing.CreatedAt)
	if err == nil {
		existing.Entries, err = r.entries(ctx, tx, existing.ID)
		if err != nil {
			return domain.Transaction{}, err
		}
		if err = tx.Commit(); err != nil {
			return domain.Transaction{}, err
		}
		return existing, nil
	}
	if err != sql.ErrNoRows {
		return domain.Transaction{}, err
	}
	if input.CreatedAt.IsZero() {
		input.CreatedAt = time.Now().UTC()
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO ledger_transactions(tenant_id,kind,idempotency_key,reverses_txn_id,reason,created_at) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6) RETURNING id::text`, input.TenantID, input.Kind, input.IdempotencyKey, input.ReversesTxnID, input.Reason, input.CreatedAt).Scan(&input.ID)
	if err != nil {
		return domain.Transaction{}, err
	}
	for _, e := range input.Entries {
		var entryID int64
		if err = tx.QueryRowContext(ctx, `INSERT INTO ledger_entries(txn_id,account_id,direction,amount_minor,currency,created_at) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, input.ID, e.AccountID, e.Direction, e.Amount, e.Currency, input.CreatedAt).Scan(&entryID); err != nil {
			return domain.Transaction{}, err
		}
		delta := e.Amount
		if e.Direction == domain.Credit {
			delta = -delta
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO account_balances(account_id,balance_minor,last_entry_id) VALUES($1,$2,$3) ON CONFLICT(account_id) DO UPDATE SET balance_minor=account_balances.balance_minor+EXCLUDED.balance_minor,last_entry_id=EXCLUDED.last_entry_id,updated_at=now()`, e.AccountID, delta, entryID); err != nil {
			return domain.Transaction{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return domain.Transaction{}, err
	}
	return input, nil
}
func (r LedgerRepo) entries(ctx context.Context, tx *sql.Tx, id string) ([]domain.Entry, error) {
	rows, err := tx.QueryContext(ctx, `SELECT account_id,direction,amount_minor,currency FROM ledger_entries WHERE txn_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Entry
	for rows.Next() {
		var e domain.Entry
		if err = rows.Scan(&e.AccountID, &e.Direction, &e.Amount, &e.Currency); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func (r LedgerRepo) ByID(ctx context.Context, id string) (domain.Transaction, error) {
	var t domain.Transaction
	err := r.DB.QueryRowContext(ctx, `SELECT id::text,tenant_id::text,kind,idempotency_key,COALESCE(reverses_txn_id::text,''),reason,created_at FROM ledger_transactions WHERE id=$1`, id).Scan(&t.ID, &t.TenantID, &t.Kind, &t.IdempotencyKey, &t.ReversesTxnID, &t.Reason, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return domain.Transaction{}, fmt.Errorf("transaction not found")
	}
	if err != nil {
		return domain.Transaction{}, err
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return domain.Transaction{}, err
	}
	defer tx.Rollback()
	t.Entries, err = r.entries(ctx, tx, id)
	return t, err
}
