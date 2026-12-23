ALTER TABLE sync_jobs ADD COLUMN since timestamptz, ADD COLUMN started timestamptz;
UPDATE sync_jobs SET cursor_id='' WHERE name='transactions';
