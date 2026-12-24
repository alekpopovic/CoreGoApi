ALTER TABLE paddle_inbox ADD COLUMN attempts integer NOT NULL DEFAULT 0,
 ADD COLUMN retry_at timestamptz NOT NULL DEFAULT now()+interval '1 minute';
CREATE INDEX inbox_due ON paddle_inbox(retry_at,id) WHERE processed_at IS NULL AND attempts<8;
