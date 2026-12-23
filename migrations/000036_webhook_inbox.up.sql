CREATE TABLE paddle_inbox(id bigserial PRIMARY KEY,event_id text UNIQUE NOT NULL,kind text NOT NULL,payload jsonb,received_at timestamptz NOT NULL DEFAULT now(),processed_at timestamptz);
CREATE INDEX paddle_processed ON paddle_inbox(processed_at);
