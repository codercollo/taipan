ALTER TABLE telegram_bots ADD COLUMN IF NOT EXISTS encrypted_token bytea;
ALTER TABLE telegram_bots ADD COLUMN IF NOT EXISTS webhook_secret text NOT NULL DEFAULT '';
