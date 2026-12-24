ALTER TABLE payments ADD COLUMN organization bigint;
UPDATE payments p SET organization=0 WHERE NOT EXISTS(SELECT FROM checkout_scopes c WHERE c.reference=p.reference AND c.organization<>0);
CREATE INDEX scoped_payments ON payments(reference,organization,updated_at DESC,id DESC);
UPDATE sync_jobs SET since=NULL,started=NULL,cursor_id='',due=now() WHERE name='transactions';
