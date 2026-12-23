DROP TABLE email_changes,login_history;
ALTER TABLE users DROP COLUMN suspended_until,DROP COLUMN deleted_at,DROP COLUMN settings;
