ALTER TABLE refund_requests ADD COLUMN check_after timestamptz NOT NULL DEFAULT now();
CREATE INDEX pending_refund_checks ON refund_requests(check_after, payment)
WHERE state = 'pending_approval' AND adjustment IS NOT NULL;
