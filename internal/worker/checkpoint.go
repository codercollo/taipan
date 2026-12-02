package worker

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type CheckpointEntry struct {
	ID                                    int64
	TxnID, AccountID, Direction, Currency string
	Amount                                int64
	CreatedAt                             time.Time
}

func ComputeCheckpointHash(previous string, entries []CheckpointEntry) string {
	hash := previous
	for _, entry := range entries {
		line := strings.Join([]string{hash, strconv.FormatInt(entry.ID, 10), entry.TxnID, entry.AccountID, entry.Direction, strconv.FormatInt(entry.Amount, 10), entry.Currency, entry.CreatedAt.UTC().Format(time.RFC3339Nano)}, "|")
		digest := sha256.Sum256([]byte(line))
		hash = hex.EncodeToString(digest[:])
	}
	return hash
}

func CreateLedgerCheckpoint(ctx context.Context, db *sql.DB, now func() time.Time) error {
	if now == nil {
		now = time.Now
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var lastID int64
	var previousHash string
	if err = tx.QueryRowContext(ctx, `SELECT last_entry_id,export_hash FROM ledger_checkpoints ORDER BY id DESC LIMIT 1`).Scan(&lastID, &previousHash); err == sql.ErrNoRows {
		lastID = 0
		previousHash = ""
	} else if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.id,e.txn_id::text,e.account_id::text,e.direction,e.amount_minor,e.currency,e.created_at FROM ledger_entries e WHERE e.id>$1 ORDER BY e.id`, lastID)
	if err != nil {
		return err
	}
	defer rows.Close()
	entries := []CheckpointEntry{}
	for rows.Next() {
		var e CheckpointEntry
		if err := rows.Scan(&e.ID, &e.TxnID, &e.AccountID, &e.Direction, &e.Amount, &e.Currency, &e.CreatedAt); err != nil {
			return err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(entries) == 0 {
		return tx.Commit()
	}
	lastID = entries[len(entries)-1].ID
	exportHash := ComputeCheckpointHash(previousHash, entries)
	if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_checkpoints(last_entry_id,export_hash,created_at) VALUES($1,$2,$3)`, lastID, exportHash, now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

func VerifyLedgerCheckpoints(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT id,last_entry_id,export_hash FROM ledger_checkpoints ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	previousLast := int64(0)
	previousHash := ""
	for rows.Next() {
		var checkpointID, lastID int64
		var expected string
		if err := rows.Scan(&checkpointID, &lastID, &expected); err != nil {
			return err
		}
		entries, err := readCheckpointEntries(ctx, db, previousLast, lastID)
		if err != nil {
			return err
		}
		actual := ComputeCheckpointHash(previousHash, entries)
		if actual != expected {
			return fmt.Errorf("ledger checkpoint %d hash mismatch", checkpointID)
		}
		previousLast, previousHash = lastID, expected
	}
	return rows.Err()
}

func readCheckpointEntries(ctx context.Context, db *sql.DB, after, through int64) ([]CheckpointEntry, error) {
	rows, err := db.QueryContext(ctx, `SELECT e.id,e.txn_id::text,e.account_id::text,e.direction,e.amount_minor,e.currency,e.created_at FROM ledger_entries e WHERE e.id>$1 AND e.id<=$2 ORDER BY e.id`, after, through)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []CheckpointEntry{}
	for rows.Next() {
		var e CheckpointEntry
		if err := rows.Scan(&e.ID, &e.TxnID, &e.AccountID, &e.Direction, &e.Amount, &e.Currency, &e.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
