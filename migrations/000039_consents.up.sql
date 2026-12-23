CREATE TABLE consent_events(id bigserial PRIMARY KEY,account bigint NOT NULL REFERENCES users ON DELETE CASCADE,purpose text NOT NULL,policy_version text NOT NULL,granted boolean NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX consent_account ON consent_events(account,id DESC);
CREATE FUNCTION scrub_audit_actor() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE audit_events SET actor=NULL WHERE actor=OLD.id;
 UPDATE org_events SET actor=NULL WHERE actor=OLD.id;
 UPDATE role_history SET actor=0 WHERE actor=OLD.id;
 UPDATE role_history SET account=0 WHERE account=OLD.id;
 RETURN OLD;
END
$$;
CREATE TRIGGER scrub_deleted_actor AFTER DELETE ON users FOR EACH ROW EXECUTE FUNCTION scrub_audit_actor();
