ALTER TABLE permissions ADD CONSTRAINT permissions_code_key UNIQUE (code);
CREATE INDEX tokens_user_scope_idx ON tokens(user_id, scope);
CREATE INDEX tokens_expiry_idx ON tokens(expiry);
