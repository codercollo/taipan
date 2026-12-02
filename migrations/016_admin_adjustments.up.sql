CREATE TABLE IF NOT EXISTS admin_adjustment_audits (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id), actor text NOT NULL, approver text NOT NULL,
  reason text NOT NULL, idempotency_key text NOT NULL UNIQUE, created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (actor <> approver)
);
