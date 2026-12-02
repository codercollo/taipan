ALTER TABLE entitlements ADD COLUMN IF NOT EXISTS reminder_enabled boolean NOT NULL DEFAULT true;
ALTER TABLE entitlements ADD COLUMN IF NOT EXISTS reminder_sent_at timestamptz;

CREATE TABLE IF NOT EXISTS referral_rewards (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  referrer_account_id bigint NOT NULL REFERENCES accounts(id),
  referred_account_id bigint NOT NULL REFERENCES accounts(id),
  payment_id uuid NOT NULL UNIQUE REFERENCES payments(id),
  amount_minor bigint NOT NULL CHECK (amount_minor > 0),
  currency char(3) NOT NULL,
  credited_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS referral_rewards_pending_idx ON referral_rewards(credited_at) WHERE credited_at IS NULL;
