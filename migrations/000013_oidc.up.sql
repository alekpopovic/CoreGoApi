CREATE TABLE identities(issuer text,subject text,user_id bigint REFERENCES users ON DELETE CASCADE,PRIMARY KEY(issuer,subject));
CREATE TABLE oauth_states(state text PRIMARY KEY,verifier text NOT NULL,nonce text NOT NULL,user_id bigint REFERENCES users ON DELETE CASCADE,expiry timestamptz NOT NULL);
