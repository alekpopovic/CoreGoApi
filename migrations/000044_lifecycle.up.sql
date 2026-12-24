ALTER TABLE subscriptions ADD COLUMN grace_until timestamptz;
ALTER TABLE subscription_history ADD COLUMN tier text, ADD COLUMN seats int;
CREATE INDEX subscription_scope ON subscriptions(organization,user_id,occurred_at DESC);
CREATE TABLE trial_claims(organization bigint PRIMARY KEY REFERENCES organizations ON DELETE CASCADE, subscription_id text NOT NULL, started timestamptz NOT NULL);
INSERT INTO trial_claims SELECT DISTINCT ON(organization) organization,s.id,h.at_time FROM subscriptions s JOIN subscription_history h ON h.subscription_id=s.id JOIN organizations o ON o.id=s.organization WHERE h.status='trialing' ORDER BY organization,h.at_time;
