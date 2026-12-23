ALTER TABLE org_roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_roles FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_roles ON org_roles USING(org_id=NULLIF(current_setting('corego.org',true),'')::bigint);
CREATE TABLE role_history(id bigserial PRIMARY KEY,actor bigint NOT NULL,account bigint NOT NULL,previous text[] NOT NULL,assigned text[] NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX role_history_time ON role_history(created_at);
