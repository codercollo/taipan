INSERT INTO plans(id,name,monthly_fee_minor,fee_bps,limits,active) VALUES
  ('00000000-0000-0000-0000-000000000101','Free',0,1200,'{"posts":5,"footer":1,"custom_bot":0,"coupons":0,"tiers":0,"instant_payout":0}',true),
  ('00000000-0000-0000-0000-000000000102','Starter',150000,800,'{"posts":50,"footer":1,"custom_bot":0,"coupons":1,"tiers":0,"instant_payout":0}',true),
  ('00000000-0000-0000-0000-000000000103','Pro',400000,400,'{"posts":500,"footer":0,"custom_bot":1,"coupons":1,"tiers":1,"instant_payout":1}',true),
  ('00000000-0000-0000-0000-000000000104','Business',1000000,200,'{"posts":-1,"footer":0,"custom_bot":1,"coupons":1,"tiers":1,"instant_payout":1}',true)
ON CONFLICT (name) DO UPDATE SET
  monthly_fee_minor = EXCLUDED.monthly_fee_minor,
  fee_bps = EXCLUDED.fee_bps,
  limits = EXCLUDED.limits,
  active = EXCLUDED.active;
