package data

import (
	"context"
	"time"
)

// QueueReminders creates an in-app notice and the selected deliveries atomically.
// A stable key deduplicates workers and repeated provider events.
func (m Models) QueueReminders(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, `WITH candidates AS (
 SELECT user_id,'trial_ending' AS kind,'trial:'||id||':'||extract(epoch FROM valid_until)::text AS marker,
 'Your trial ends within 72 hours. Review your subscription before renewal.' AS en,
 'Probni period ističe u naredna 72 sata. Proverite pretplatu pre obnove.' AS sr
 FROM subscriptions WHERE status='trialing' AND valid_until>now() AND valid_until<=now()+interval '72 hours' AND valid_until>now()+interval '24 hours'
 UNION ALL SELECT s.user_id,'trial_ending','trial24:'||s.id||':'||extract(epoch FROM s.valid_until)::text,
 'Your '||s.tier||' trial ends at '||to_char(s.valid_until AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI')||' UTC. Review renewal in the billing portal.',
 'Proba za '||s.tier||' ističe '||to_char(s.valid_until AT TIME ZONE 'UTC','DD.MM.YYYY HH24:MI')||' UTC. Proverite obnovu na portalu.'
 FROM subscriptions s WHERE status='trialing' AND valid_until>now() AND valid_until<=now()+interval '24 hours'
 AND NOT EXISTS(SELECT FROM notices WHERE dedup='trial:'||s.id||':'||extract(epoch FROM s.valid_until)::text AND created_at>now()-interval '12 hours')
 UNION ALL SELECT b.user_id,'payment_failed','failed:'||p.id,
 'Payment failed. Check your payment method in the billing portal.',
 'Uplata nije uspela. Proverite način plaćanja na portalu.'
 FROM payments p JOIN billing_accounts b USING(reference) WHERE p.status='past_due' AND updated_at>now()-interval '7 days'
 UNION ALL SELECT user_id,'past_due','past:'||id||':'||extract(epoch FROM coalesce(grace_until,valid_until,occurred_at))::text,
 'Your subscription is overdue. Open the portal to resolve the outstanding payment.',
 'Pretplata kasni sa uplatom. Otvorite portal da izmirite dugovanje.'
 FROM subscriptions WHERE status='past_due' AND occurred_at>now()-interval '7 days'
 ), added AS (
 INSERT INTO notices(user_id,message,event,dedup)
 SELECT u.id,CASE WHEN u.settings->>'locale'='sr' THEN c.sr ELSE c.en END,c.kind,c.marker
 FROM candidates c JOIN users u ON u.id=c.user_id WHERE u.deleted_at IS NULL AND NOT EXISTS(SELECT FROM notices n WHERE n.dedup=c.marker)
 ORDER BY c.marker LIMIT 500 ON CONFLICT(dedup) DO NOTHING RETURNING id,user_id)
 INSERT INTO deliveries(notice_id,channel)
 SELECT a.id,channel FROM added a LEFT JOIN notification_prefs p USING(user_id)
 CROSS JOIN unnest(ARRAY['email','push','integration']) channel
 WHERE (channel='email' AND coalesce(p.email,true)) OR (channel='push' AND p.push IS NOT NULL) OR (channel='integration' AND p.webhook)`)
	return err
}
