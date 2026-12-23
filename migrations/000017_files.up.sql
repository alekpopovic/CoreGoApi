CREATE TABLE files(id text PRIMARY KEY,owner bigint REFERENCES users ON DELETE SET NULL,public boolean NOT NULL,mime text NOT NULL,content bytea,remote boolean NOT NULL,expires timestamptz);
CREATE INDEX file_owner ON files(owner);
