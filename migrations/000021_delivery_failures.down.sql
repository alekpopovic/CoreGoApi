DROP INDEX pending_delivery;
ALTER TABLE deliveries DROP COLUMN failed_at, DROP COLUMN last_error;
CREATE INDEX pending_delivery ON deliveries(due) WHERE sent IS NULL;
