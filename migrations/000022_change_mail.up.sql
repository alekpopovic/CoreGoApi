ALTER TABLE mail_jobs DROP CONSTRAINT mail_jobs_kind_check,
 ADD COLUMN destination citext,
 ADD CONSTRAINT mail_jobs_kind_check CHECK (kind IN ('welcome','activation','password-reset','email-change')),
 ADD CHECK ((kind='email-change')=(destination IS NOT NULL));
