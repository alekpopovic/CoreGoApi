DROP INDEX single_owner;
ALTER TABLE organizations DROP COLUMN owner_id;
CREATE FUNCTION delete_owned_orgs() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM organizations WHERE id IN (SELECT org_id FROM members WHERE role='owner' AND user_id=OLD.id);
 RETURN OLD;
END $$;
CREATE TRIGGER delete_owned BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION delete_owned_orgs();
