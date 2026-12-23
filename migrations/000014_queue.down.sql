DROP INDEX pending_jobs; ALTER TABLE mail_jobs DROP COLUMN priority,DROP COLUMN failed_at,DROP COLUMN token_hash;
