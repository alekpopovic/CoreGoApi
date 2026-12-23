CREATE TABLE notification_prefs(user_id bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,email boolean NOT NULL,push jsonb);
CREATE TABLE notices(id bigserial PRIMARY KEY,user_id bigint REFERENCES users ON DELETE CASCADE,created_at timestamptz NOT NULL DEFAULT now(),message text NOT NULL);
CREATE INDEX notice_user ON notices(user_id,id DESC);
CREATE TABLE deliveries(id bigserial PRIMARY KEY,notice_id bigint REFERENCES notices ON DELETE CASCADE,channel text NOT NULL,due timestamptz DEFAULT now(),attempts int DEFAULT 0,sent timestamptz);
CREATE INDEX pending_delivery ON deliveries(due) WHERE sent IS NULL;
