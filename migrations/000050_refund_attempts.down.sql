-- Never discard adjustment history to restore the old single-refund schema.
DO $$ BEGIN
 IF EXISTS (SELECT payment FROM refund_requests GROUP BY payment HAVING count(*)>1) THEN
   RAISE EXCEPTION 'Archive additional refund attempts before downgrading';
 END IF;
END $$;
DROP INDEX refund_by_key,refund_by_adjustment,refund_in_progress;
ALTER TABLE refund_requests DROP COLUMN id, DROP COLUMN retry_key, ADD PRIMARY KEY(payment);
