ALTER TABLE payments ADD COLUMN IF NOT EXISTS reversed_at timestamptz;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS reversal_ledger_txn_id uuid REFERENCES ledger_transactions(id);
