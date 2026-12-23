ALTER TABLE billing_accounts ADD COLUMN attempt text, ADD COLUMN selection text;
ALTER TABLE subscriptions ADD COLUMN customer text;
CREATE TABLE payments(id text PRIMARY KEY,reference text NOT NULL REFERENCES billing_accounts(reference) ON DELETE CASCADE, status text NOT NULL,total text NOT NULL,currency text NOT NULL,updated_at timestamptz NOT NULL);
CREATE INDEX payment_ref ON payments(reference,updated_at DESC);
CREATE TABLE sync_jobs(name text PRIMARY KEY, due timestamptz NOT NULL DEFAULT now(), cursor_id text NOT NULL DEFAULT '');
INSERT INTO sync_jobs(name) VALUES('transactions'),('subscriptions');
