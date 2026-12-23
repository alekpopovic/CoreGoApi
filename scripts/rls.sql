-- Exercise tenant isolation as a role that cannot bypass RLS.
BEGIN;
CREATE ROLE corego_rls_probe NOSUPERUSER NOBYPASSRLS;
GRANT SELECT,INSERT,UPDATE,DELETE ON resources,org_roles TO corego_rls_probe;
INSERT INTO users(id,name,email,password_hash,activated) VALUES(-1,'Probe','probe@example.invalid','fixture',true);
INSERT INTO organizations(id,name,owner_id) VALUES(-1,'A',-1),(-2,'B',-1);
INSERT INTO resources(id,org_id,payload) VALUES(-1,-1,'{}'),(-2,-2,'{}');
INSERT INTO org_roles VALUES(-1,'producer',true),(-2,'producer',false);
SET LOCAL ROLE corego_rls_probe;
DO $$
BEGIN
 IF EXISTS(SELECT FROM resources) THEN RAISE EXCEPTION 'unscoped read'; END IF;
 PERFORM set_config('corego.org','-1',true);
 IF (SELECT count(*) FROM resources)<>1 OR EXISTS(SELECT FROM resources WHERE org_id<>-1) THEN RAISE EXCEPTION 'unexpected scope'; END IF;
 IF (SELECT count(*) FROM org_roles)<>1 OR EXISTS(SELECT FROM org_roles WHERE org_id<>-1) THEN RAISE EXCEPTION 'unexpected role scope'; END IF;
 DELETE FROM resources WHERE org_id=-2;
 IF FOUND THEN RAISE EXCEPTION 'cross tenant delete'; END IF;
 BEGIN
  INSERT INTO resources(id,org_id,payload) VALUES(-3,-2,'{}');
  RAISE EXCEPTION 'cross tenant insert';
 EXCEPTION WHEN insufficient_privilege THEN NULL;
 END;
END $$;
ROLLBACK;
