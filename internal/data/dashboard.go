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
'accounts',(SELECT count(*) FROM users WHERE deleted_at IS NULL),
'organizations',(SELECT count(*) FROM organizations),
'pending',(SELECT count(*) FROM deliveries WHERE failed_at IS NULL AND sent IS NULL)+(SELECT count(*) FROM mail_jobs WHERE failed_at IS NULL),
'failures',coalesce((SELECT jsonb_agg(item ORDER BY failed_at DESC) FROM
 (SELECT * FROM (
 SELECT 'deliveries' AS queue,id,channel AS kind,failed_at,last_error AS reason FROM deliveries WHERE failed_at IS NOT NULL
 UNION ALL
 SELECT 'jobs',id,kind,failed_at,'attempts exhausted' FROM mail_jobs WHERE failed_at IS NOT NULL
 ) failed ORDER BY failed_at DESC LIMIT 50) item),'[]'))`).Scan(&summary)
	return summary, err
}
