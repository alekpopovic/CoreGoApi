package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func (m Models) Payments(ctx context.Context, id, org int64, txn, before string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(t ORDER BY updated_at DESC,id DESC),'[]') FROM (SELECT id,status,total,currency,updated_at FROM payments JOIN billing_accounts USING(reference) WHERE user_id=$1 AND organization=$4 AND ($2='' OR (id=$2 AND status='completed'))
 AND ($3='' OR (updated_at,id)<(SELECT p.updated_at,p.id FROM payments p JOIN billing_accounts b USING(reference) WHERE p.id=$3 AND b.user_id=$1 AND p.organization=$4))
 ORDER BY updated_at DESC,id DESC LIMIT 100)t`, id, txn, before, org).Scan(&out)
	if err == nil && txn != "" && string(out) == "[]" {
		return nil, ErrRecordNotFound
	}
	return out, err
}
func (m Models) BillingIdentity(ctx context.Context, id, org int64) (sub, customer, status string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `SELECT id,coalesce(customer,''),status FROM subscriptions WHERE user_id=$1 AND organization=$2 AND status IN ('active','trialing','past_due','paused') ORDER BY occurred_at DESC LIMIT 1`, id, org).Scan(&sub, &customer, &status)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrRecordNotFound
	}
	return
}

func (m Models) ReserveRefund(ctx context.Context, id string, actor int64, ref, item string, amount int64) error {
	return m.ReserveAdjustment(ctx, id, actor, ref, item, amount, "")
}

func (m Models) ReserveAdjustment(ctx context.Context, id string, actor int64, ref, item string, amount int64, key string) error {
	return m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		var total int64
		err := db.QueryRowContext(ctx, "SELECT total::bigint FROM payments WHERE id=$1 AND status='completed' AND total ~ '^[0-9]+$' FOR UPDATE", id).Scan(&total)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEditConflict
		}
		if err != nil {
			return err
		}
		var used int64
		var busy bool
		err = db.QueryRowContext(ctx, `SELECT coalesce(sum(coalesce(actual_minor,amount_minor,$2::bigint)) FILTER(WHERE state='approved'),0),
 coalesce(bool_or(state NOT IN ('approved','rejected','rejected_request')),false) FROM refund_requests WHERE payment=$1`, id, total).Scan(&used, &busy)
		if err != nil {
			return err
		}
		if busy || amount > total-used || amount < 0 || used > 0 && (key == "" || amount == 0) {
			return ErrEditConflict
		}
		res, err := db.ExecContext(ctx, `INSERT INTO refund_requests(payment,actor,request_ref,item_id,amount_minor,retry_key)
 VALUES($1,$2,$3,nullif($4,''),nullif($5::bigint,0),nullif($6,'')) ON CONFLICT DO NOTHING`, id, actor, ref, item, amount, key)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if n == 0 && err == nil {
			return ErrEditConflict
		}
		return err
	})
}

func (m Models) RejectAdjustment(ctx context.Context, ref string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, "UPDATE refund_requests SET state='rejected_request',updated_at=now() WHERE request_ref=$1 AND adjustment IS NULL AND state='submitted'", ref)
	return err
}
func (m Models) RefundStatus(ctx context.Context, id, adj, state string, at time.Time, reason string, actual ...string) error {
	amount := ""
	if len(actual) > 0 {
		amount = actual[0]
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, "UPDATE refund_requests SET actual_minor=coalesce(nullif($6,'')::numeric,actual_minor),adjustment=$2,state=$3,updated_at=$4 WHERE payment=$1 AND ((adjustment IS NULL AND (request_ref IS NULL OR right($5,length(request_ref)+2)='['||request_ref||']')) OR adjustment=$2) AND (updated_at IS NULL OR updated_at<$4)", id, adj, state, at, reason, amount)
	return err
}

// ClaimRefundCheck leases one known adjustment. Never repeat the original POST.
func (m Models) ClaimRefundCheck(ctx context.Context) (payment, adjustment, ref string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `WITH pending AS (
		SELECT id FROM refund_requests
		WHERE ((state='pending_approval' AND adjustment IS NOT NULL) OR (state='submitted' AND request_ref IS NOT NULL)) AND check_after<=now()
		ORDER BY check_after,payment LIMIT 1 FOR UPDATE SKIP LOCKED
	)
	UPDATE refund_requests r SET check_after=now()+interval '10 minutes'
	FROM pending WHERE pending.id=r.id RETURNING r.payment,coalesce(r.adjustment,''),coalesce(r.request_ref,'')`).Scan(&payment, &adjustment, &ref)
	return
}

func (m Models) PendingRefund(ctx context.Context, payment string) (adjustment, ref string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `SELECT coalesce(adjustment,''),coalesce(request_ref,'') FROM refund_requests
 WHERE payment=$1 AND state IN ('pending_approval','submitted')`, payment).Scan(&adjustment, &ref)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrRecordNotFound
	}
	return
}
