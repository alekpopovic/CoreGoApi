package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func (m Models) Payments(ctx context.Context, id int64, txn, before string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(t ORDER BY updated_at DESC,id DESC),'[]') FROM (SELECT id,status,total,currency,updated_at FROM payments JOIN billing_accounts USING(reference) WHERE user_id=$1 AND ($2='' OR (id=$2 AND status='completed'))
 AND ($3='' OR (updated_at,id)<(SELECT p.updated_at,p.id FROM payments p JOIN billing_accounts b USING(reference) WHERE p.id=$3 AND b.user_id=$1))
 ORDER BY updated_at DESC,id DESC LIMIT 100)t`, id, txn, before).Scan(&out)
	if err == nil && txn != "" && string(out) == "[]" {
		return nil, ErrRecordNotFound
	}
	return out, err
}
func (m Models) BillingIdentity(ctx context.Context, id, org int64) (sub, customer string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `SELECT id,coalesce(customer,'') FROM subscriptions WHERE user_id=$1 AND organization=$2 AND status IN ('active','trialing','past_due') ORDER BY occurred_at DESC LIMIT 1`, id, org).Scan(&sub, &customer)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrRecordNotFound
	}
	return
}

func (m Models) ReserveRefund(ctx context.Context, id string, actor int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := m.DB.ExecContext(ctx, "INSERT INTO refund_requests(payment,actor) SELECT id,$2 FROM payments WHERE id=$1 AND status='completed' ON CONFLICT DO NOTHING", id, actor)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrEditConflict
	}
	return err
}
func (m Models) RefundStatus(ctx context.Context, id, adj, state string, at time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, "UPDATE refund_requests SET adjustment=$2,state=$3,updated_at=$4 WHERE payment=$1 AND (adjustment IS NULL OR adjustment=$2) AND (updated_at IS NULL OR updated_at<$4)", id, adj, state, at)
	return err
}

// ClaimRefundCheck leases one known adjustment. Never repeat the original POST.
func (m Models) ClaimRefundCheck(ctx context.Context) (payment, adjustment string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `WITH pending AS (
		SELECT payment FROM refund_requests
		WHERE state='pending_approval' AND adjustment IS NOT NULL AND check_after<=now()
		ORDER BY check_after,payment LIMIT 1 FOR UPDATE SKIP LOCKED
	)
	UPDATE refund_requests r SET check_after=now()+interval '10 minutes'
	FROM pending WHERE pending.payment=r.payment RETURNING r.payment,r.adjustment`).Scan(&payment, &adjustment)
	return
}
