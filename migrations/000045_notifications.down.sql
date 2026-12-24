DROP INDEX user_notices,failed_renewals,trials_due;
ALTER TABLE notices DROP COLUMN event,DROP COLUMN dedup;
