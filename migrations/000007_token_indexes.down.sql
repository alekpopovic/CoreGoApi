DROP INDEX tokens_expiry_idx;
DROP INDEX tokens_user_scope_idx;
ALTER TABLE permissions DROP CONSTRAINT permissions_code_key;
