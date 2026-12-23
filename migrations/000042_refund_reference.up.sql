ALTER TABLE refund_requests ADD COLUMN request_ref text UNIQUE, ADD COLUMN item_id text, ADD COLUMN amount_minor bigint CHECK(amount_minor>0);
CREATE INDEX unresolved_refunds ON refund_requests(check_after,payment) WHERE state='submitted';
