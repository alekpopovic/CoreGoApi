ALTER TABLE mail_jobs ADD COLUMN priority integer NOT NULL DEFAULT 0, ADD COLUMN failed_at timestamptz, ADD COLUMN token_hash bytea;
CREATE INDEX pending_jobs ON mail_jobs(priority DESC,due) WHERE failed_at IS NULL;
