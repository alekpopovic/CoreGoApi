CREATE TABLE billing_accounts(
 user_id bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
 reference text NOT NULL UNIQUE,
 checkout_url text,
 reserved_until timestamptz
);
CREATE TABLE subscriptions(
 id text PRIMARY KEY,
 user_id bigint NOT NULL REFERENCES billing_accounts ON DELETE CASCADE,
 status text NOT NULL,
 valid_until timestamptz,
 occurred_at timestamptz NOT NULL,
 event_id text UNIQUE NOT NULL
);
CREATE INDEX subscriptions_account ON subscriptions(user_id,occurred_at DESC);
