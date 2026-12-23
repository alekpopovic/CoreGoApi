ALTER TABLE users ADD COLUMN suspended_until timestamptz, ADD COLUMN deleted_at timestamptz, ADD COLUMN settings jsonb NOT NULL DEFAULT '{}';
CREATE TABLE login_history(id bigserial PRIMARY KEY,user_id bigint REFERENCES users ON DELETE CASCADE,device text,created_at timestamptz DEFAULT now());
CREATE INDEX history_user ON login_history(user_id,id);
CREATE TABLE email_changes(user_id bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,address citext,hash bytea,expires timestamptz);
