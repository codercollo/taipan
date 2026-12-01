CREATE TABLE IF NOT EXISTS accounts (id bigserial PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenants(id), type text NOT NULL, owner_ref text NOT NULL DEFAULT '', currency char(3) NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (tenant_id, type, owner_ref, currency));
CREATE TABLE IF NOT EXISTS ledger_transactions (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id), kind text NOT NULL, idempotency_key text NOT NULL UNIQUE, reverses_txn_id uuid UNIQUE REFERENCES ledger_transactions(id), reason text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS ledger_entries (id bigserial PRIMARY KEY, txn_id uuid NOT NULL REFERENCES ledger_transactions(id), account_id bigint NOT NULL REFERENCES accounts(id), direction char(1) NOT NULL CHECK (direction IN ('D','C')), amount_minor bigint NOT NULL CHECK (amount_minor > 0), currency char(3) NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS account_balances (account_id bigint PRIMARY KEY REFERENCES accounts(id), balance_minor bigint NOT NULL DEFAULT 0, last_entry_id bigint, updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS ledger_checkpoints (id bigserial PRIMARY KEY, last_entry_id bigint NOT NULL, export_hash text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());

CREATE OR REPLACE FUNCTION reject_ledger_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'ledger tables are append-only'; END $$;
DROP TRIGGER IF EXISTS ledger_transactions_immutable ON ledger_transactions;
CREATE TRIGGER ledger_transactions_immutable BEFORE UPDATE OR DELETE ON ledger_transactions FOR EACH ROW EXECUTE FUNCTION reject_ledger_mutation();
DROP TRIGGER IF EXISTS ledger_entries_immutable ON ledger_entries;
CREATE TRIGGER ledger_entries_immutable BEFORE UPDATE OR DELETE ON ledger_entries FOR EACH ROW EXECUTE FUNCTION reject_ledger_mutation();

CREATE OR REPLACE FUNCTION assert_ledger_transaction_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE bad boolean;
BEGIN
  SELECT EXISTS (SELECT 1 FROM ledger_entries e WHERE e.txn_id = NEW.txn_id GROUP BY e.currency HAVING COALESCE(SUM(e.amount_minor) FILTER (WHERE e.direction='D'),0) <> COALESCE(SUM(e.amount_minor) FILTER (WHERE e.direction='C'),0)) INTO bad;
  IF bad THEN RAISE EXCEPTION 'ledger transaction % is not balanced', NEW.txn_id; END IF;
  RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS ledger_entries_balanced ON ledger_entries;
CREATE CONSTRAINT TRIGGER ledger_entries_balanced AFTER INSERT ON ledger_entries DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION assert_ledger_transaction_balanced();
