DROP INDEX unresolved_refunds;
ALTER TABLE refund_requests DROP COLUMN request_ref,DROP COLUMN item_id,DROP COLUMN amount_minor;
