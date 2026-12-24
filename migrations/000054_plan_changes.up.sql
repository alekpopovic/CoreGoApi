ALTER TABLE subscriptions ADD COLUMN auto_seats boolean NOT NULL DEFAULT false,
 ADD COLUMN provider_price text;
CREATE TABLE plan_changes(
 subscription_id text PRIMARY KEY REFERENCES subscriptions ON DELETE CASCADE,
 plan text NOT NULL, price text NOT NULL, seats int NOT NULL CHECK(seats BETWEEN 1 AND 1000),
 due timestamptz NOT NULL, state text NOT NULL DEFAULT 'scheduled', automatic boolean NOT NULL DEFAULT false
);
CREATE INDEX plan_changes_due ON plan_changes(due) WHERE state='scheduled';
CREATE INDEX auto_seat_subscriptions ON subscriptions(organization) WHERE auto_seats;
