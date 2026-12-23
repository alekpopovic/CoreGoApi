ALTER TABLE users ADD COLUMN passkey_handle uuid UNIQUE NOT NULL DEFAULT gen_random_uuid();
CREATE TABLE passkeys(id bigserial PRIMARY KEY,owner bigint NOT NULL REFERENCES users ON DELETE CASCADE, credential_id bytea UNIQUE NOT NULL,credential jsonb NOT NULL,created_at timestamptz DEFAULT now());
CREATE INDEX passkeys_owner ON passkeys(owner);
CREATE TABLE ceremonies(id text PRIMARY KEY,owner bigint REFERENCES users ON DELETE CASCADE,version integer,session jsonb NOT NULL,expires timestamptz DEFAULT now()+interval '3 minutes');
CREATE INDEX ceremony_expiry ON ceremonies(expires);
