ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_transactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE payments ENABLE ROW LEVEL SECURITY;
ALTER TABLE payouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE outbox ENABLE ROW LEVEL SECURITY;

CREATE POLICY tenant_accounts ON accounts USING (tenant_id::text = current_setting('app.tenant_id', true));
CREATE POLICY tenant_transactions ON ledger_transactions USING (tenant_id::text = current_setting('app.tenant_id', true));
CREATE POLICY tenant_payments ON payments USING (tenant_id::text = current_setting('app.tenant_id', true));
CREATE POLICY tenant_payouts ON payouts USING (tenant_id::text = current_setting('app.tenant_id', true));
