ALTER TABLE payouts ADD COLUMN IF NOT EXISTS currency char(3) NOT NULL DEFAULT 'KES';
CREATE TABLE IF NOT EXISTS payout_events (id bigserial PRIMARY KEY, payout_id uuid NOT NULL REFERENCES payouts(id), status text NOT NULL, provider_ref text NOT NULL DEFAULT '', reason text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now());
