package data

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrTrialUsed = errors.New("trial already used for this organization")

type Subscription struct {
	Price     string          `json:"-"`
	Plan      string          `json:"plan,omitempty"`
	AutoSeats bool            `json:"auto_seats"`
	Change    json.RawMessage `json:"scheduled_plan,omitempty"`
	Grace     *time.Time      `json:"grace_until,omitempty"`
	Tier      string          `json:"tier"`
	Seats     int             `json:"seats"`
	Status    string          `json:"status"`
	Until     *time.Time      `json:"valid_until,omitempty"`
	Pro       bool            `json:"pro"`
}

func (m Models) Subscription(ctx context.Context, id int64) (Subscription, error) {
	return m.ScopedSubscription(ctx, id, 0)
}
func (m Models) ScopedSubscription(ctx context.Context, id, org int64) (Subscription, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var s Subscription
	var change []byte
	err := m.Users.DB.QueryRowContext(ctx, `SELECT coalesce(provider_price,''),auto_seats,(SELECT json_build_object('plan',plan,'seats',seats,'effective_at',due,'state',state,'automatic',automatic) FROM plan_changes WHERE subscription_id=subscriptions.id),tier,seats,status,valid_until,grace_until,coalesce((status IN ('active','trialing') AND valid_until>now()) OR (status='past_due' AND grace_until>now()),false) AS pro FROM subscriptions WHERE user_id=$1 AND organization=$2 ORDER BY pro DESC,occurred_at DESC LIMIT 1`, id, org).Scan(&s.Price, &s.AutoSeats, &change, &s.Tier, &s.Seats, &s.Status, &s.Until, &s.Grace, &s.Pro)
	if errors.Is(err, sql.ErrNoRows) {
		return Subscription{Status: "free", Tier: "free"}, nil
	}
	s.Change = change
	return s, err
}

// Reserve one checkout per account. Provider calls run outside the transaction.
func (m Models) ReserveCheckout(ctx context.Context, u *User, selection string, org int64, trial ...bool) (ref, link, attempt string, err error) {
	return m.ReserveSeats(ctx, u, selection, org, 0, len(trial) > 0 && trial[0])
}

func (m Models) ReserveSeats(ctx context.Context, u *User, selection string, org int64, seats int, trial bool) (ref, link, attempt string, err error) {
	err = m.Transaction(ctx, func(tx Models) error {
		if e := tx.Users.Lock(ctx, u); e != nil {
			return e
		}
		if org > 0 {
			if e := tx.BillingOwner(ctx, org, u.ID); e != nil {
				return e
			}
		}
		var e error
		db := tx.Users.DB
		if _, e = db.ExecContext(ctx, "INSERT INTO billing_accounts(user_id,reference) VALUES($1,$2) ON CONFLICT DO NOTHING", u.ID, rand.Text()); e != nil {
			return e
		}
		var busy bool
		var previous string
		if e = db.QueryRowContext(ctx, "SELECT reference,coalesce(attempt,''),coalesce(selection,''),coalesce(checkout_url,''),coalesce(reserved_until>now(),false) FROM billing_accounts WHERE user_id=$1 FOR UPDATE", u.ID).Scan(&ref, &attempt, &previous, &link, &busy); e != nil {
			return e
		}
		s, e := tx.ScopedSubscription(ctx, u.ID, org)
		if e != nil {
			return e
		}
		if trial {
			var used bool
			if e = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM trial_claims WHERE organization=$1)", org).Scan(&used); e != nil {
				return e
			}
			if used {
				return ErrTrialUsed
			}
		}
		// Recheck under the same organization lock used by invite acceptance.
		if seats > 0 {
			var count int
			if e = db.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE org_id=$1", org).Scan(&count); e != nil {
				return e
			}
			if count > seats {
				return ErrEditConflict
			}
		}
		if s.Pro || s.Status == "past_due" || s.Status == "paused" {
			return ErrEditConflict
		}
		if busy {
			if link == "" || selection != previous {
				return ErrEditConflict
			}
			return nil
		}
		attempt = rand.Text()
		link = ""
		_, e = db.ExecContext(ctx, "UPDATE billing_accounts SET attempt=$2,selection=$3,checkout_url=NULL,reserved_until=now()+interval '30 minutes' WHERE user_id=$1", u.ID, attempt, selection)
		if e == nil {
			_, e = db.ExecContext(ctx, "INSERT INTO checkout_scopes(attempt,reference,organization,requested_trial,seats) VALUES($1,$2,$3,$4,nullif($5::int,0))", attempt, ref, org, trial, seats)
		}
		return e
	})
	return
}
func (m Models) SaveCheckout(ctx context.Context, ref, attempt, link string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := m.DB.ExecContext(ctx, "UPDATE billing_accounts SET checkout_url=$2,reserved_until=now()+interval '30 minutes' WHERE reference=$1 AND attempt=$3 AND reserved_until>now() AND (checkout_url IS NULL OR checkout_url=$2)", ref, link, attempt)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrEditConflict
	}
	return err
}

type Pricing struct {
	Price                     string
	Tier, Amount, Currency    string
	Seats, Periods, GraceDays int
}

func (m Models) ApplySubscription(ctx context.Context, ref, sub, event, status, customer, attempt string, until *time.Time, at time.Time, plan Pricing) error {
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
		var org int64
		var requestedTrial bool
		if attempt != "" {
			err = db.QueryRowContext(ctx, "UPDATE checkout_scopes SET retired_at=NULL WHERE reference=$1 AND attempt=$2 RETURNING organization,requested_trial", ref, attempt).Scan(&org, &requestedTrial)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
		}
		if (status == "trialing" || (requestedTrial && status == "active")) && org != 0 {
			var claimed string
			err = db.QueryRowContext(ctx, `INSERT INTO trial_claims VALUES($1,$2,$3) ON CONFLICT(organization) DO UPDATE SET started=least(trial_claims.started,excluded.started) RETURNING subscription_id`, org, sub, at).Scan(&claimed)
			if err != nil {
				return err
			}
			if claimed != sub && status == "trialing" {
				status = "duplicate_trial"
			}
		}
		if status == "canceled" && plan.Price == "" {
			// A retired price may disappear from configuration before the final event.
			err = db.QueryRowContext(ctx, "SELECT tier,seats FROM subscriptions WHERE id=$1 AND user_id=$2 AND organization=$3", sub, id, org).Scan(&plan.Tier, &plan.Seats)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		res, err := db.ExecContext(ctx, `INSERT INTO subscriptions(id,user_id,event_id,status,valid_until,occurred_at,customer,organization,tier,seats,currency,annual_minor) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,nullif($12,'')::numeric*$10::int*$13::int)
ON CONFLICT(id) DO UPDATE SET grace_until=CASE WHEN $4='past_due' THEN CASE WHEN subscriptions.status='past_due' THEN subscriptions.grace_until WHEN subscriptions.status='active' AND $14::int>0 THEN $6::timestamptz+make_interval(days=>$14::int) END END,tier=excluded.tier,seats=excluded.seats,currency=excluded.currency,annual_minor=excluded.annual_minor,customer=$7,event_id=$3,status=$4,valid_until=$5,occurred_at=$6 WHERE subscriptions.user_id=$2 AND ((subscriptions.occurred_at<$6 AND subscriptions.event_id<>$3) OR
 (subscriptions.occurred_at=$6 AND subscriptions.status='unrecognized_plan' AND $4='canceled'))`, sub, id, event, status, until, at, customer, org, plan.Tier, plan.Seats, plan.Currency, plan.Amount, plan.Periods, plan.GraceDays)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		if _, err = db.ExecContext(ctx, `UPDATE subscriptions SET provider_price=coalesce(nullif($2,''),provider_price) WHERE id=$1`, sub, plan.Price); err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, `DELETE FROM plan_changes WHERE subscription_id=$1 AND ($2='canceled' OR (state='submitted' AND price=$3 AND seats=$4))`, sub, status, plan.Price, plan.Seats); err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "INSERT INTO subscription_history(subscription_id,at_time,status,tier,seats) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", sub, at, status, plan.Tier, plan.Seats); err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, "UPDATE billing_accounts SET checkout_url=NULL,attempt=NULL,reserved_until=NULL WHERE user_id=$1 AND attempt=$2", id, attempt)
		return err
	})
}

type PaymentTotals struct{ Total, Tax, Fee, Earnings string }

func (m Models) Payment(ctx context.Context, ref, attempt, id, status, currency, total, link string, at time.Time) error {
	return m.RecordPayment(ctx, ref, attempt, id, status, currency, PaymentTotals{Total: total}, link, at)
}
func (m Models) RecordPayment(ctx context.Context, ref, attempt, id, status, currency string, t PaymentTotals, link string, at time.Time) error {
	total := t.Total
	return m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		var current bool
		err := db.QueryRowContext(ctx, `INSERT INTO payments(id,reference,status,currency,total,updated_at,tax_minor,fee_minor,earnings_minor,organization)
 SELECT $1,b.reference,$3,$4,$5,$6,nullif($8,'')::numeric,nullif($9,'')::numeric,nullif($10,'')::numeric,CASE WHEN $7='' THEN 0 ELSE c.organization END FROM billing_accounts b
 LEFT JOIN checkout_scopes c ON c.reference=b.reference AND c.attempt=$7
 WHERE b.reference=$2 AND ($7='' OR c.attempt IS NOT NULL)
ON CONFLICT(id) DO UPDATE SET organization=coalesce(payments.organization,excluded.organization),
 tax_minor=CASE WHEN payments.updated_at=$6 THEN coalesce(payments.tax_minor,excluded.tax_minor) WHEN payments.updated_at<$6 THEN coalesce(excluded.tax_minor,payments.tax_minor) ELSE payments.tax_minor END,
 fee_minor=CASE WHEN payments.updated_at=$6 THEN coalesce(payments.fee_minor,excluded.fee_minor) WHEN payments.updated_at<$6 THEN coalesce(excluded.fee_minor,payments.fee_minor) ELSE payments.fee_minor END,
 earnings_minor=CASE WHEN payments.updated_at=$6 THEN coalesce(payments.earnings_minor,excluded.earnings_minor) WHEN payments.updated_at<$6 THEN coalesce(excluded.earnings_minor,payments.earnings_minor) ELSE payments.earnings_minor END,
 status=CASE WHEN payments.updated_at<$6 THEN $3 ELSE payments.status END,
 total=CASE WHEN payments.updated_at<$6 THEN $5 ELSE payments.total END,
 currency=CASE WHEN payments.updated_at<$6 THEN $4 ELSE payments.currency END,updated_at=greatest(payments.updated_at,$6)
 WHERE (payments.updated_at<$6 OR payments.organization IS NULL OR (payments.updated_at=$6 AND (
   (payments.fee_minor IS NULL AND excluded.fee_minor IS NOT NULL)
   OR (payments.tax_minor IS NULL AND excluded.tax_minor IS NOT NULL)
   OR (payments.earnings_minor IS NULL AND excluded.earnings_minor IS NOT NULL)))) AND payments.reference=$2
 AND (payments.organization IS NULL OR payments.organization=excluded.organization)
 RETURNING updated_at=$6`, id, ref, status, currency, total, at, attempt, t.Tax, t.Fee, t.Earnings).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil || !current {
			return err
		}
		if (status == "draft" || status == "ready") && strings.HasPrefix(link, "https://") && attempt != "" {
			_, err = db.ExecContext(ctx, "UPDATE billing_accounts SET checkout_url=$3 WHERE reference=$1 AND attempt=$2 AND checkout_url IS NULL AND reserved_until>now()", ref, attempt, link)
		} else if status == "canceled" {
			_, err = db.ExecContext(ctx, `WITH retired AS (UPDATE billing_accounts SET checkout_url=NULL,attempt=NULL,selection=NULL,reserved_until=NULL WHERE reference=$1 AND attempt=$2 RETURNING reference)
 UPDATE checkout_scopes SET retired_at=now() WHERE reference IN (SELECT reference FROM retired) AND attempt=$2`, ref, attempt)
		} else if status == "completed" || status == "paid" {
			_, err = db.ExecContext(ctx, "UPDATE billing_accounts SET checkout_url=NULL WHERE reference=$1 AND attempt=$2", ref, attempt)
		}
		return err
	})
}
func (m Models) ClaimSync(ctx context.Context, name string) (string, *time.Time, error) {
	var since *time.Time
	var cursor string
	err := m.DB.QueryRowContext(ctx, "UPDATE sync_jobs SET started=coalesce(started,now()),due=now()+interval '2 minutes' WHERE name=$1 AND due<=now() RETURNING cursor_id,since", name).Scan(&cursor, &since)
	return cursor, since, err
}
func (m Models) FinishSync(ctx context.Context, name, cursor string) error {
	_, err := m.DB.ExecContext(ctx, "UPDATE sync_jobs SET cursor_id=$2,since=CASE WHEN $2='' THEN started-interval '5 minutes' ELSE since END,started=CASE WHEN $2<>'' THEN started END,due=now()+CASE WHEN $2='' THEN interval '10 minutes' ELSE interval '2 seconds' END WHERE name=$1", name, cursor)
	return err
}

// Only release a rejected attempt. A timeout can still produce a transaction.
func (m Models) ReleaseRejected(ctx context.Context, ref, attempt string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, `WITH retired AS (UPDATE billing_accounts SET reserved_until=NULL,attempt=NULL,selection=NULL WHERE reference=$1 AND attempt=$2 AND checkout_url IS NULL RETURNING reference)
 UPDATE checkout_scopes SET retired_at=now() WHERE reference IN (SELECT reference FROM retired) AND attempt=$2`, ref, attempt)
	return err
}

func (m Models) SubscriptionHistory(ctx context.Context, user, org int64) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(snapshot ORDER BY at_time DESC),'[]') FROM
 (SELECT s.id,h.status,h.at_time,h.tier,h.seats FROM subscription_history h JOIN subscriptions s ON s.id=h.subscription_id
 WHERE s.user_id=$1 AND s.organization=$2 ORDER BY h.at_time DESC,s.id LIMIT 100) snapshot`, user, org).Scan(&out)
	return out, err
}
