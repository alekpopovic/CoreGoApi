package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

func (m Models) Enabled(ctx context.Context, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var enabled bool
	err := m.DB.QueryRowContext(ctx, "SELECT coalesce((SELECT enabled FROM feature_controls WHERE name=$1),true)", name).Scan(&enabled)
	return enabled, err
}
func (m Models) Control(ctx context.Context, action, name string, id int64, enabled bool) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	q := "UPDATE organizations SET name=$1 WHERE id=$2"
	if action == "feature" {
		_, err := m.Users.DB.ExecContext(ctx, "INSERT INTO feature_controls VALUES($1,$2) ON CONFLICT(name) DO UPDATE SET enabled=$2", name, enabled)
		return err
	}
	if action == "activate" {
		q = "UPDATE users SET activated=true,version=version+1 WHERE id=$2 AND NOT activated AND deleted_at IS NULL AND $1::text=''"
	}
	res, e := m.Users.DB.ExecContext(ctx, q, name, id)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e == nil && n == 0 {
		return ErrRecordNotFound
	}
	return e
}
func (m Models) AdminRows(ctx context.Context, section, search, state string, after int64, lastSubscription string, f AdminFilter) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var q string
	args := []any{after}
	switch section {
	case "review":
		q = `SELECT * FROM (
    SELECT 'plan:'||subscription_id AS id,plan AS detail,state,due FROM plan_changes WHERE state IN ('submitted','failed')
    UNION ALL SELECT 'refund:'||payment,'refund',state,requested_at FROM refund_requests WHERE state IN ('submitted','pending_approval')
    UNION ALL SELECT 'payment:'||id,currency,status,updated_at FROM payments WHERE status IN ('draft','ready','paid','past_due')
   ) pending WHERE id>$1 AND due<=now()-interval '30 minutes' ORDER BY id LIMIT 50`
		args = []any{lastSubscription}
	case "configuration":
		q = "SELECT id,actor,source,previous,current_value,created_at FROM configuration_history WHERE ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 50"
	case "coupons":
		q = "SELECT id,code,discount,enabled,updated_at FROM checkout_coupons WHERE id>$1 AND code ILIKE '%'||$2||'%' ORDER BY id LIMIT 50"
		args = append(args, search)
	case "security":
		q = "SELECT id,user_id,event,created_at FROM notices WHERE event IN ('new_device','password_changed','failed_signins') AND ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 50"
	case "webhooks":
		q = "SELECT id,kind,received_at,processed_at,attempts,retry_at FROM paddle_inbox WHERE ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 50"
	case "sessions":
		q = "SELECT session_id AS id,user_id,max(expiry) AS expires FROM tokens WHERE session_id>$1 AND scope IN ('authentication','refresh') AND expiry>now() GROUP BY session_id,user_id ORDER BY session_id LIMIT 50"
	case "keys":
		q = "SELECT k.id,k.user_id,k.scope,k.expires FROM api_keys k JOIN users u ON k.user_id=u.id WHERE k.id>$1 AND k.version=u.version AND k.expires>now() ORDER BY k.id LIMIT 50"
	case "permissions":
		q = "SELECT id,actor,account,previous,assigned,created_at FROM role_history WHERE ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 50"
	case "errors":
		q = "SELECT id,method,path,status,created_at FROM audit_events WHERE status>=500 AND ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 50"
	case "queue", "deliveries":
		source := "SELECT id,kind,attempts,due,failed_at,CASE WHEN failed_at IS NOT NULL THEN 'attempts exhausted' END AS reason FROM mail_jobs"
		if section == "deliveries" {
			source = "SELECT id,channel AS kind,attempts,due,failed_at,last_error AS reason FROM deliveries WHERE sent IS NULL"
		}
		q = `SELECT * FROM (SELECT *,CASE WHEN failed_at IS NOT NULL THEN 'failed' WHEN attempts>0 THEN 'retrying' ELSE 'pending' END AS state FROM (` + source + `) items WHERE id>$1) jobs
 WHERE ($2='' OR state=$2) AND kind ILIKE '%'||$3||'%' ORDER BY id LIMIT 50`
		args = append(args, state, search)
	case "users":
		q = `SELECT * FROM (SELECT id,name,email,CASE WHEN deleted_at IS NOT NULL THEN 'deleted' WHEN suspended_until>now() THEN 'locked' WHEN activated THEN 'active' ELSE 'pending' END AS state,ARRAY(SELECT role FROM user_roles WHERE user_id=users.id) AS roles FROM users WHERE id>$1 AND (name ILIKE '%'||$2||'%' OR email::text ILIKE '%'||$2||'%')) accounts WHERE ($3='' OR state=$3) ORDER BY id LIMIT 50`
		args = append(args, search, state)
	case "organizations":
		q = "SELECT id,name,owner_id FROM organizations WHERE id>$1 AND (name ILIKE '%'||$2||'%' OR id::text=$2) ORDER BY id LIMIT 50"
		args = append(args, search)
	case "audit":
		q = "SELECT id,actor,method,path,status,created_at FROM audit_events WHERE ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 50"
	case "subscriptions":
		q = `SELECT s.id,s.user_id,s.organization,s.status,s.tier,s.valid_until,s.grace_until,s.seats,
 CASE WHEN s.organization=0 THEN 1 ELSE (SELECT count(*) FROM members WHERE org_id=s.organization) END AS used_seats
 FROM subscriptions s WHERE (s.user_id>$1 OR ($2::text<>'' AND s.user_id=$1 AND s.id>$2))
 AND (nullif($5,'')::date IS NULL OR s.occurred_at>=nullif($5,'')::date::timestamp AT TIME ZONE 'UTC')
 AND (nullif($6,'')::date IS NULL OR s.occurred_at<(nullif($6,'')::date+1)::timestamp AT TIME ZONE 'UTC')
 AND ($3='' OR s.status=$3) AND ($4='' OR s.id ILIKE '%'||$4||'%' OR s.tier ILIKE '%'||$4||'%' OR s.organization::text=$4 OR s.user_id::text=$4)
 ORDER BY s.user_id,s.id LIMIT 50`
		args = append(args, lastSubscription, state, search, f.From, f.To)
	case "growth":
		q = `WITH period AS (SELECT date_trunc('month',now() AT TIME ZONE 'UTC') AS last_month),
  registrations AS (SELECT date_trunc('month',created_at AT TIME ZONE 'UTC') AS month,count(*) AS signups
   FROM users,period WHERE created_at>=(last_month-interval '11 months') AT TIME ZONE 'UTC' AND created_at<=now() GROUP BY 1)
  SELECT to_char(m,'YYYY-MM') AS month,coalesce(signups,0) AS registrations
  FROM period CROSS JOIN LATERAL generate_series(last_month-interval '11 months', last_month,interval '1 month') m
  LEFT JOIN registrations ON month=m ORDER BY m`
		args = nil
	case "monthly":
		q = `WITH totals AS (
 SELECT to_char(p.updated_at AT TIME ZONE 'UTC','YYYY-MM') AS month,p.currency,p.total::numeric AS gross,p.tax_minor,p.fee_minor,p.earnings_minor,
 coalesce((SELECT sum(coalesce(actual_minor,amount_minor,p.total::numeric)) FROM refund_requests WHERE payment=p.id AND state='approved'),0) AS refunded
 FROM payments p
 WHERE p.status='completed' AND p.total ~ '^[0-9]+$'
 AND p.updated_at >= (date_trunc('month',now() AT TIME ZONE 'UTC')-interval '11 months') AT TIME ZONE 'UTC'
 AND (nullif($2,'')::date IS NULL OR p.updated_at>=nullif($2,'')::date::timestamp AT TIME ZONE 'UTC')
 AND (nullif($3,'')::date IS NULL OR p.updated_at<(nullif($3,'')::date+1)::timestamp AT TIME ZONE 'UTC')
 AND p.updated_at <= now() AND ($1='' OR p.currency=upper($1)))
 SELECT month,currency,count(*) AS payments,sum(gross)::text AS gross_minor,sum(refunded)::text AS refunded_minor,
 sum(gross-refunded)::text AS net_minor,
 CASE WHEN count(tax_minor)=count(*) THEN sum(tax_minor)::text END AS tax_minor,
 CASE WHEN count(fee_minor)=count(*) THEN sum(fee_minor)::text END AS fee_minor,
 CASE WHEN count(earnings_minor)=count(*) THEN sum(earnings_minor)::text END AS earnings_minor,
 count(*) FILTER(WHERE fee_minor IS NULL OR tax_minor IS NULL OR earnings_minor IS NULL) AS incomplete
 FROM totals GROUP BY month,currency ORDER BY currency,month`
		args = []any{search, f.From, f.To}
	case "refunds":
		q = "SELECT p.id,p.total,p.currency,r.state,r.adjustment,coalesce((SELECT sum(coalesce(actual_minor,amount_minor,p.total::numeric)) FROM refund_requests WHERE payment=p.id AND state='approved'),0)::text AS refunded_minor FROM payments p LEFT JOIN LATERAL (SELECT state,adjustment FROM refund_requests WHERE payment=p.id ORDER BY id DESC LIMIT 1) r ON true WHERE p.status='completed' AND ($1='' OR p.id<$1) ORDER BY p.id DESC LIMIT 50"
		args = []any{lastSubscription}
	case "recurring":
		q = `SELECT currency,round(sum(annual_minor)/12,2) AS mrr_minor,sum(annual_minor) AS arr_minor,count(*) AS active
 FROM subscriptions WHERE status='active' AND valid_until>now() AND annual_minor IS NOT NULL GROUP BY currency ORDER BY currency`
		args = nil
	case "churn":
		q = `WITH baseline AS (SELECT DISTINCT ON(subscription_id) subscription_id,status FROM subscription_history WHERE at_time<=now()-interval '30 days' ORDER BY subscription_id,at_time DESC)
 SELECT count(*) AS active_at_start,count(*) FILTER(WHERE s.status='canceled') AS canceled,
 round(100.0*count(*) FILTER(WHERE s.status='canceled')/nullif(count(*),0),2) AS churn_percent
 FROM baseline b JOIN subscriptions s ON s.id=b.subscription_id WHERE b.status='active'`
		args = nil
	case "revenue":
		q = "SELECT currency,sum(total::numeric)::text AS gross_minor FROM payments WHERE status='completed' AND total ~ '^[0-9]+$' GROUP BY currency ORDER BY currency"
		args = nil
	case "roles":
		q = "SELECT name,ARRAY(SELECT code FROM role_permissions JOIN permissions ON permission_id=id WHERE role=name ORDER BY code) AS permissions FROM roles ORDER BY name"
		args = nil
	case "plans":
		q = "SELECT * FROM plan_limits ORDER BY name"
		args = nil
	default:
		return nil, ErrRecordNotFound
	}
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, "SELECT coalesce(jsonb_agg(t),'[]') FROM ("+q+") t", args...).Scan(&out)
	return out, err
}

func (m Models) UpdateLimits(ctx context.Context, l Limits) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var name string
	e := m.Users.DB.QueryRowContext(ctx, `UPDATE plan_limits SET organizations=$2,resources=$3,members=$4,storage_bytes=$5 WHERE name=$1 RETURNING name`, l.Name, l.Organizations, l.Resources, l.Members, l.Bytes).Scan(&name)
	if e == sql.ErrNoRows {
		return ErrRecordNotFound
	}
	return e
}

// Configure binds an administrator to a single transaction for the audit triggers.
func (m Models) Configure(ctx context.Context, actor int64, apply func(Models) error) error {
	return m.Transaction(ctx, func(tx Models) error {
		if _, e := tx.Users.DB.ExecContext(ctx, "SELECT set_config('corego.actor',$1::bigint::text,true)", actor); e != nil {
			return e
		}
		return apply(tx)
	})
}
