CREATE TABLE organizations(id bigserial PRIMARY KEY,name text NOT NULL,settings jsonb NOT NULL DEFAULT '{}');
CREATE TABLE members(org_id bigint REFERENCES organizations ON DELETE CASCADE,user_id bigint REFERENCES users ON DELETE CASCADE,role text NOT NULL CHECK(role IN ('owner','editor','reader')),PRIMARY KEY(org_id,user_id));
CREATE INDEX members_user ON members(user_id);
CREATE TABLE invitations(org_id bigint REFERENCES organizations ON DELETE CASCADE,email citext,role text CHECK(role IN ('reader','editor')),expiry timestamptz DEFAULT now()+interval '7 days',PRIMARY KEY(org_id,email));
CREATE TABLE resources(id bigserial PRIMARY KEY,org_id bigint NOT NULL REFERENCES organizations ON DELETE CASCADE,payload jsonb NOT NULL);
CREATE INDEX resources_org ON resources(org_id,id);
ALTER TABLE resources ENABLE ROW LEVEL SECURITY;
ALTER TABLE resources FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON resources USING(org_id=NULLIF(current_setting('corego.org',true),'')::bigint) WITH CHECK(org_id=NULLIF(current_setting('corego.org',true),'')::bigint);
CREATE FUNCTION delete_owned_orgs() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM organizations WHERE id IN (SELECT org_id FROM members WHERE role='owner' AND user_id=OLD.id);
 RETURN OLD;
END $$;
CREATE TRIGGER delete_owned BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION delete_owned_orgs();
