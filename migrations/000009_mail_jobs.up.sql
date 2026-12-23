CREATE TABLE mail_jobs (
    id bigserial PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    user_version integer NOT NULL,
    kind text NOT NULL CHECK(kind IN ('welcome','activation','password-reset')),
    attempts integer NOT NULL DEFAULT 0,
    due timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, kind, user_version)
);
CREATE INDEX mail_jobs_due ON mail_jobs(due);
