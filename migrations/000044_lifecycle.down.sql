DROP TABLE trial_claims;
DROP INDEX subscription_scope;
ALTER TABLE subscription_history DROP COLUMN tier,DROP COLUMN seats;
ALTER TABLE subscriptions DROP COLUMN grace_until;
