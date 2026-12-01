CREATE TABLE IF NOT EXISTS asset_jobs (
    id bigserial PRIMARY KEY,
    asset_id uuid NOT NULL UNIQUE REFERENCES assets(id) ON DELETE CASCADE,
    status text NOT NULL DEFAULT 'QUEUED',
    attempts integer NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    completed_at timestamptz
);
CREATE INDEX IF NOT EXISTS asset_jobs_pending_idx ON asset_jobs(status, id);
