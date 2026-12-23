CREATE TABLE trusted_devices(id bigserial PRIMARY KEY,owner bigint NOT NULL REFERENCES users ON DELETE CASCADE,version int NOT NULL,label text NOT NULL,digest bytea UNIQUE NOT NULL,expires timestamptz NOT NULL DEFAULT now()+interval '30 days');
CREATE INDEX trusted_owner ON trusted_devices(owner,expires);
CREATE INDEX audit_age ON audit_events(created_at);
