DROP INDEX IF EXISTS assets_telegram_file_idx;
ALTER TABLE assets DROP COLUMN IF EXISTS telegram_bot_id;
ALTER TABLE assets DROP COLUMN IF EXISTS telegram_file_id;
