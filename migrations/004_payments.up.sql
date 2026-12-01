ALTER TABLE payments ADD COLUMN IF NOT EXISTS external_reference text;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS checkout_request_id text;
CREATE UNIQUE INDEX IF NOT EXISTS payments_tenant_external_reference_uq ON payments(tenant_id, external_reference) WHERE external_reference IS NOT NULL;
CREATE INDEX IF NOT EXISTS payments_checkout_request_id_idx ON payments(checkout_request_id) WHERE checkout_request_id IS NOT NULL;
