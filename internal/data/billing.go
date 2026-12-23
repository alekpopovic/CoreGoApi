package data

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"
)

type Subscription struct {
	Status string     `json:"status"`
	Until  *time.Time `json:"valid_until,omitempty"`
	Pro    bool       `json:"pro"`
}

func (m Models) Subscription(ctx context.Context, id int64) (Subscription, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var s Subscription
	err := m.Users.DB.QueryRowContext(ctx, `SELECT status,valid_until,status IN ('active','trialing') AND coalesce(valid_until>now(),false) AS pro FROM subscriptions WHERE user_id=$1 ORDER BY pro DESC,occurred_at DESC LIMIT 1`, id).Scan(&s.Status, &s.Until, &s.Pro)
	if errors.Is(err, sql.ErrNoRows) {
		return Subscription{Status: "free"}, nil
	}
	return s, err
}

// Reserve one checkout per account. Provider calls run outside the transaction.
func (m Models) ReserveCheckout(ctx context.Context, u *User) (ref, link string, err error) {
	err = m.Transaction(ctx, func(tx Models) error {
		if e := tx.Users.Lock(ctx, u); e != nil {
			return e
		}
		s, e := tx.Subscription(ctx, u.ID)
		if e != nil {
			return e
		}
		if s.Pro || s.Status == "past_due" {
			return ErrEditConflict
		}
		db := tx.Users.DB
		if _, e = db.ExecContext(ctx, "INSERT INTO billing_accounts(user_id,reference) VALUES($1,$2) ON CONFLICT DO NOTHING", u.ID, rand.Text()); e != nil {
			return e
		}
		var busy bool
		if e = db.QueryRowContext(ctx, "SELECT reference,coalesce(checkout_url,''),coalesce(reserved_until>now(),false) FROM billing_accounts WHERE user_id=$1 FOR UPDATE", u.ID).Scan(&ref, &link, &busy); e != nil {
			return e
		}
		if busy {
			if link == "" {
				return ErrEditConflict
			}
			return nil
		}
		link = ""
		_, e = db.ExecContext(ctx, "UPDATE billing_accounts SET checkout_url=NULL,reserved_until=now()+interval '30 seconds' WHERE user_id=$1", u.ID)
		return e
	})
	return
}
func (m Models) SaveCheckout(ctx context.Context, ref, link string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, "UPDATE billing_accounts SET checkout_url=$2,reserved_until=now()+interval '30 minutes' WHERE reference=$1 AND reserved_until>now()", ref, link)
	return err
}
func (m Models) ApplySubscription(ctx context.Context, ref, sub, event, status string, until *time.Time, at time.Time) error {
	return m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		var id int64
		err := db.QueryRowContext(ctx, "SELECT user_id FROM billing_accounts WHERE reference=$1 FOR UPDATE", ref).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		res, err := db.ExecContext(ctx, `INSERT INTO subscriptions(id,user_id,event_id,status,valid_until,occurred_at) VALUES($1,$2,$3,$4,$5,$6)
ON CONFLICT(id) DO UPDATE SET event_id=$3,status=$4,valid_until=$5,occurred_at=$6 WHERE subscriptions.user_id=$2 AND subscriptions.occurred_at<$6 AND subscriptions.event_id<>$3`, sub, id, event, status, until, at)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		_, err = db.ExecContext(ctx, "UPDATE billing_accounts SET checkout_url=NULL,reserved_until=NULL WHERE user_id=$1", id)
		return err
	})
}
