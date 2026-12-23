CREATE TABLE plan_limits(name text PRIMARY KEY,organizations int NOT NULL CHECK(organizations>0),resources int NOT NULL CHECK(resources>0),members int NOT NULL CHECK(members>0),storage_bytes bigint NOT NULL CHECK(storage_bytes>0));
INSERT INTO plan_limits VALUES ('free',3,100,5,104857600),('pro',30,1000,50,1073741824);
ALTER TABLE files ADD COLUMN size_bytes bigint;
UPDATE files SET size_bytes=octet_length(content);
ALTER TABLE subscriptions ADD COLUMN organization bigint NOT NULL DEFAULT 0;
CREATE TABLE checkout_scopes(attempt text PRIMARY KEY,reference text NOT NULL REFERENCES billing_accounts(reference) ON DELETE CASCADE,organization bigint NOT NULL,created_at timestamptz DEFAULT now());
