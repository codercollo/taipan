ALTER TABLE assets ADD COLUMN IF NOT EXISTS telegram_file_id text NOT NULL DEFAULT '';
ALTER TABLE assets ADD COLUMN IF NOT EXISTS telegram_bot_id text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS assets_telegram_file_idx ON assets(telegram_bot_id, telegram_file_id) WHERE telegram_file_id <> '';
