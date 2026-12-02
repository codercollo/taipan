ALTER TABLE tenant_plans ADD COLUMN IF NOT EXISTS pending_plan_id uuid REFERENCES plans(id);
