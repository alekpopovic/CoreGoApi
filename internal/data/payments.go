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
