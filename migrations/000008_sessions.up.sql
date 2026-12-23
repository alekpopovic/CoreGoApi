ALTER TABLE tokens ADD COLUMN session_id bigserial;
CREATE INDEX tokens_session_idx ON tokens(user_id, session_id);
INSERT INTO permissions(code) VALUES ('users:manage');
CREATE TABLE authenticators (
    user_id bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    secret bytea NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    last_step bigint NOT NULL DEFAULT 0
);
