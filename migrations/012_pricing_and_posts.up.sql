CREATE TABLE IF NOT EXISTS price_plans (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('subscription', 'tier', 'drop')),
    price_minor bigint NOT NULL CHECK (price_minor >= 0),
    currency char(3) NOT NULL,
    duration_days integer CHECK (duration_days IS NULL OR duration_days > 0),
    scope text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS price_plans_tenant_active_idx ON price_plans(tenant_id, active);

CREATE TABLE IF NOT EXISTS coupons (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    code text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('percent', 'fixed')),
    value bigint NOT NULL CHECK (value > 0),
    max_uses bigint NOT NULL CHECK (max_uses > 0),
    used_count bigint NOT NULL DEFAULT 0 CHECK (used_count >= 0 AND used_count <= max_uses),
    expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, code)
);

CREATE TABLE IF NOT EXISTS coupon_redemptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    coupon_id uuid NOT NULL REFERENCES coupons(id),
    payment_id uuid NOT NULL REFERENCES payments(id),
    viewer_id uuid REFERENCES viewers(id),
    redeemed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (coupon_id, payment_id)
);

CREATE TABLE IF NOT EXISTS price_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    actor text NOT NULL,
    entity text NOT NULL,
    before jsonb NOT NULL DEFAULT '{}',
    after jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS posts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    asset_id uuid REFERENCES assets(id),
    caption text NOT NULL DEFAULT '',
    access_type text NOT NULL CHECK (access_type IN ('public', 'subscribers', 'pay_per_drop') OR (access_type LIKE 'tier:%' AND length(access_type) > 5)),
    price_minor bigint CHECK (price_minor IS NULL OR price_minor >= 0),
    tier_id text,
    position integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS posts_tenant_position_idx ON posts(tenant_id, position, created_at);

CREATE TABLE IF NOT EXISTS deliveries (
    id bigserial PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    viewer_id uuid NOT NULL REFERENCES viewers(id),
    asset_id uuid NOT NULL REFERENCES assets(id),
    delivered_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS deliveries_asset_viewer_idx ON deliveries(asset_id, viewer_id, delivered_at);

ALTER TABLE payments ADD COLUMN IF NOT EXISTS coupon_id uuid REFERENCES coupons(id);
