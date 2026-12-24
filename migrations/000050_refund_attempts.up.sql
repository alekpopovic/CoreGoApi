ALTER TABLE refund_requests DROP CONSTRAINT refund_requests_pkey,
 ADD COLUMN id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 ADD COLUMN retry_key text;
CREATE UNIQUE INDEX refund_by_key ON refund_requests(payment,retry_key);
CREATE UNIQUE INDEX refund_by_adjustment ON refund_requests(adjustment) WHERE adjustment IS NOT NULL;
CREATE UNIQUE INDEX refund_in_progress ON refund_requests(payment) WHERE state IN ('submitted','pending_approval');
