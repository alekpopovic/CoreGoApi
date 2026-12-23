DROP TABLE payments,sync_jobs;
ALTER TABLE subscriptions DROP COLUMN customer;
ALTER TABLE billing_accounts DROP COLUMN attempt,DROP COLUMN selection;
