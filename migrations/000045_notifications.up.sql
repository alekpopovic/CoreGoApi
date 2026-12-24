ALTER TABLE notices ADD COLUMN event text NOT NULL DEFAULT 'new_device',ADD COLUMN dedup text UNIQUE;
CREATE INDEX trials_due ON subscriptions(valid_until) WHERE status='trialing';
CREATE INDEX failed_renewals ON payments(updated_at) WHERE status='past_due';
CREATE INDEX user_notices ON notices(user_id,id DESC);
