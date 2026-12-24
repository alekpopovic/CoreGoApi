ALTER TABLE payments ADD COLUMN tax_minor numeric, ADD COLUMN fee_minor numeric, ADD COLUMN earnings_minor numeric;
ALTER TABLE refund_requests ADD COLUMN actual_minor numeric;
