ALTER TABLE payments DROP COLUMN IF EXISTS reversal_ledger_txn_id;
ALTER TABLE payments DROP COLUMN IF EXISTS reversed_at;
