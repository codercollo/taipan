DROP TABLE IF EXISTS referral_rewards;
ALTER TABLE entitlements DROP COLUMN IF EXISTS reminder_sent_at;
ALTER TABLE entitlements DROP COLUMN IF EXISTS reminder_enabled;
