DROP TABLE checkout_scopes;
ALTER TABLE subscriptions DROP COLUMN organization;
ALTER TABLE files DROP COLUMN size_bytes;
DROP TABLE plan_limits;
