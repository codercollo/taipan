CREATE TABLE IF NOT EXISTS entitlements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id), viewer_id uuid NOT NULL REFERENCES viewers(id),
  scope text NOT NULL, starts_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, source_payment_id uuid NOT NULL UNIQUE REFERENCES payments(id),
  revoked_at timestamptz, revoke_reason text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS entitlements_active_viewer_idx ON entitlements(tenant_id, viewer_id, expires_at) WHERE revoked_at IS NULL;
