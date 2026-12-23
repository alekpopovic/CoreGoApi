ALTER TABLE deliveries ADD COLUMN failed_at timestamptz, ADD COLUMN last_error text;
UPDATE deliveries SET failed_at=now(),last_error='attempts exhausted' WHERE sent IS NULL AND attempts>=5 AND due<=now();
DROP INDEX pending_delivery;
CREATE INDEX pending_delivery ON deliveries(due,id) WHERE sent IS NULL AND failed_at IS NULL;
