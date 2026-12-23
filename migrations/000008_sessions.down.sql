-- Never silently remove a second factor from active accounts.
DO $$ BEGIN
    IF EXISTS(SELECT 1 FROM authenticators WHERE enabled) THEN
        RAISE EXCEPTION 'Disable enrolled authenticators before rollback';
    END IF;
END $$;
DROP TABLE authenticators;
DELETE FROM permissions WHERE code = 'users:manage';
DELETE FROM tokens WHERE scope = 'refresh';
ALTER TABLE tokens DROP COLUMN session_id;
