INSERT INTO plan_limits VALUES ('business',30,5000,250,1073741824),('enterprise',30,25000,1000,1073741824);
ALTER TABLE subscriptions ADD COLUMN tier text NOT NULL DEFAULT 'pro' REFERENCES plan_limits,
 ADD COLUMN seats integer NOT NULL DEFAULT 1,ADD COLUMN currency text,ADD COLUMN annual_minor numeric;
CREATE TABLE subscription_history(subscription_id text REFERENCES subscriptions ON DELETE CASCADE,at_time timestamptz,status text NOT NULL,PRIMARY KEY(subscription_id,at_time));
INSERT INTO subscription_history SELECT id,occurred_at,status FROM subscriptions;
