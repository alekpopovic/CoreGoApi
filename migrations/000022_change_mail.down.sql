DELETE FROM mail_jobs WHERE kind='email-change';
ALTER TABLE mail_jobs DROP COLUMN destination, DROP CONSTRAINT mail_jobs_kind_check,
 ADD CONSTRAINT mail_jobs_kind_check CHECK (kind IN ('welcome','activation','password-reset'));
