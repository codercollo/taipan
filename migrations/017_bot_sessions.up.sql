CREATE TABLE IF NOT EXISTS bot_sessions (
  bot_id text NOT NULL,
  chat_id bigint NOT NULL,
  user_id bigint NOT NULL DEFAULT 0,
  tenant_id uuid REFERENCES tenants(id),
  step text NOT NULL,
  payload jsonb NOT NULL DEFAULT '{}'::jsonb,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (bot_id, chat_id)
);
CREATE INDEX IF NOT EXISTS bot_sessions_updated_idx ON bot_sessions(updated_at);
