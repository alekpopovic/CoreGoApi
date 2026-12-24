package data

import (
	"context"
	"encoding/json"
	"time"
)

func (m Models) Dashboard(ctx context.Context) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var summary json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT jsonb_build_object(
'active',(SELECT count(*) FROM subscriptions WHERE status='active' AND valid_until>now()),
'trialing',(SELECT count(*) FROM subscriptions WHERE status='trialing' AND valid_until>now()),
'accounts',(SELECT count(*) FROM users WHERE deleted_at IS NULL),
'organizations',(SELECT count(*) FROM organizations),
'pending',(SELECT count(*) FROM deliveries WHERE failed_at IS NULL AND sent IS NULL)+(SELECT count(*) FROM mail_jobs WHERE failed_at IS NULL),
'failures',coalesce((SELECT jsonb_agg(item ORDER BY failed_at DESC) FROM
 (SELECT * FROM (
 SELECT 'deliveries' AS queue,id,channel AS kind,attempts,due,failed_at,last_error AS reason FROM deliveries WHERE failed_at IS NOT NULL
 UNION ALL
 SELECT 'jobs',id,kind,attempts,due,failed_at,'attempts exhausted' FROM mail_jobs WHERE failed_at IS NOT NULL
 ) failed ORDER BY failed_at DESC LIMIT 50) item),'[]'))`).Scan(&summary)
	return summary, err
}

func (m Models) SyncHealth(ctx context.Context) (string, error) {
	var status string
	err := m.DB.QueryRowContext(ctx, `SELECT CASE WHEN count(since)<2 THEN 'waiting' WHEN min(since)<now()-interval '30 minutes' THEN 'delayed' ELSE 'current' END FROM sync_jobs WHERE name IN ('transactions','subscriptions')`).Scan(&status)
	return status, err
}

func (m Models) BillingAlerts(ctx context.Context) (stale, exhausted, unresolved int, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM sync_jobs WHERE name IN ('subscriptions','transactions') AND (since IS NULL OR since<now()-interval '30 minutes')),
 (SELECT count(*) FROM paddle_inbox WHERE processed_at IS NULL AND attempts>=8),
 (SELECT count(*) FROM plan_changes WHERE state='failed' OR (state='submitted' AND due<now()-interval '30 minutes'))+
 (SELECT count(*) FROM refund_requests WHERE state='submitted' AND requested_at<now()-interval '30 minutes')`).Scan(&stale, &exhausted, &unresolved)
	return
}
