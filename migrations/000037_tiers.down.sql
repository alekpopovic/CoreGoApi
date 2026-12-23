DROP TABLE subscription_history;
ALTER TABLE subscriptions DROP COLUMN tier,DROP COLUMN seats,DROP COLUMN currency,DROP COLUMN annual_minor;
DELETE FROM plan_limits WHERE name IN ('business','enterprise');
