DROP INDEX IF EXISTS payments_checkout_request_id_idx;
DROP INDEX IF EXISTS payments_tenant_external_reference_uq;
ALTER TABLE payments DROP COLUMN IF EXISTS checkout_request_id;
ALTER TABLE payments DROP COLUMN IF EXISTS external_reference;
