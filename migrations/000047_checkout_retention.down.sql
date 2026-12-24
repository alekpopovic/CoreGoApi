DROP INDEX checkout_expiry;
DROP INDEX checkout_by_account;
DROP INDEX checkout_retired;
ALTER TABLE checkout_scopes DROP COLUMN requested_trial,DROP COLUMN retired_at;
