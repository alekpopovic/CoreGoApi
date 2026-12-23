ALTER TABLE tokens ADD COLUMN deadline timestamptz NOT NULL DEFAULT now()+interval '90 days';
CREATE TABLE refresh_history(hash bytea PRIMARY KEY,user_id bigint REFERENCES users ON DELETE CASCADE,session_id bigint,deadline timestamptz);
CREATE INDEX refresh_session ON refresh_history(session_id);
CREATE TABLE recovery_codes(user_id bigint REFERENCES authenticators(user_id) ON DELETE CASCADE,hash bytea PRIMARY KEY);
CREATE TABLE login_attempts(account text PRIMARY KEY,started timestamptz NOT NULL, attempts integer NOT NULL);
