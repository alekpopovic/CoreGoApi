DROP TRIGGER delete_owned ON users;
DROP FUNCTION delete_owned_orgs();
ALTER TABLE organizations ADD COLUMN owner_id bigint REFERENCES users(id) ON DELETE RESTRICT;
UPDATE organizations o SET owner_id=m.user_id FROM members m WHERE m.org_id=o.id AND m.role='owner';
ALTER TABLE organizations ALTER COLUMN owner_id SET NOT NULL;
CREATE INDEX organizations_owner ON organizations(owner_id);
CREATE UNIQUE INDEX single_owner ON members(org_id) WHERE role='owner';
