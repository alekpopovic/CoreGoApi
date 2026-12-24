CREATE TABLE admin_filters (
 user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
 label text NOT NULL CHECK(length(label) BETWEEN 1 AND 64),
 section text NOT NULL, query text NOT NULL, state text NOT NULL,
 start_day text NOT NULL, end_day text NOT NULL,
 PRIMARY KEY(user_id,label)
);
CREATE INDEX accounts_created ON users(created_at);
