CREATE TABLE api_keys(
 id bigserial PRIMARY KEY, user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
 version integer NOT NULL, digest bytea NOT NULL UNIQUE, expires timestamptz NOT NULL DEFAULT now()+interval '30 days'
);
CREATE INDEX api_keys_owner ON api_keys(user_id,expires);
