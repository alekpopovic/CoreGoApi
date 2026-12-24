package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/lib/pq"
)

type PlanChange struct {
	Sub, Plan, Price string
	Seats            int
}

func (m Models) Schedule(ctx context.Context, user, org int64, c PlanChange, due time.Time) error {
	return m.Transaction(ctx, func(tx Models) error {
		if org != 0 {
			if e := tx.BillingOwner(ctx, org, user); e != nil {
				return e
			}
		}
		res, e := tx.Users.DB.ExecContext(ctx, `INSERT INTO plan_changes(subscription_id,plan,price,seats,due)
 SELECT id,$4::text,$5::text,$6::int,$7::timestamptz FROM subscriptions WHERE user_id=$1 AND organization=$2 AND id=$3
 AND status IN ('active','trialing') AND valid_until>now()
 AND ($2=0 OR $6::int>=required_seats($2))
 ON CONFLICT(subscription_id) DO UPDATE SET plan=$4,price=$5,seats=$6,due=$7,state='scheduled',automatic=false
 WHERE plan_changes.state IN ('scheduled','failed')`, user, org, c.Sub, c.Plan, c.Price, c.Seats, due)
		return requireChanged(res, e)
	})
}

func requireChanged(res sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e == nil && n == 0 {
		return ErrEditConflict
	}
	return e
}

func (m Models) ChangeOptions(ctx context.Context, user, org int64, auto *bool) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if auto == nil {
		return requireChanged(m.DB.ExecContext(ctx, `DELETE FROM plan_changes c USING subscriptions s WHERE s.id=c.subscription_id AND s.user_id=$1 AND s.organization=$2 AND c.state IN ('scheduled','failed')`, user, org))
	}
	return requireChanged(m.DB.ExecContext(ctx, `UPDATE subscriptions SET auto_seats=$3 WHERE user_id=$1 AND organization=$2 AND organization>0 AND tier IN ('business','enterprise') AND status IN ('active','trialing','past_due','paused')`, user, org, *auto))
}

// Claim a change once. Only a matching provider snapshot can clear a dispatched change.
func (m Models) DueChange(ctx context.Context, annualTeamPrices ...string) (c PlanChange, err error) {
	err = m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		var user, org int64
		var automatic bool
		var status string
		e := db.QueryRowContext(ctx, `SELECT id,user_id,organization,status,auto_seats FROM subscriptions s
 WHERE EXISTS(SELECT FROM plan_changes WHERE subscription_id=s.id AND state='scheduled' AND due<=now())
 OR (auto_seats AND status='active' AND valid_until>now() AND provider_price IS NOT NULL AND tier IN ('business','enterprise')
 AND NOT EXISTS(SELECT FROM plan_changes WHERE subscription_id=s.id)
 AND seats<>required_seats(s.organization))
 ORDER BY occurred_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&c.Sub, &user, &org, &status, &automatic)
		if e != nil {
			return e
		}
		if org != 0 {
			if e = tx.BillingOwner(ctx, org, user); e != nil {
				return e
			}
		}
		if automatic && status == "active" {
			_, e = db.ExecContext(ctx, `INSERT INTO plan_changes(subscription_id,price,plan,seats,due,automatic)
 SELECT id,provider_price,CASE WHEN provider_price=ANY($2::text[]) THEN tier||'_annual' ELSE tier END,
 required_seats(organization),now(),true FROM subscriptions
 WHERE id=$1 AND provider_price IS NOT NULL AND tier IN ('business','enterprise') AND
 required_seats(organization)<>seats AND required_seats(organization) BETWEEN 1 AND 1000 ON CONFLICT DO NOTHING`, c.Sub, pq.Array(annualTeamPrices))
			if e != nil {
				return e
			}
		}
		return db.QueryRowContext(ctx, `UPDATE plan_changes c SET state=CASE WHEN
 s.status IN ('active','trialing') AND s.valid_until>now() AND
 (s.organization=0 OR (c.seats>=required_seats(s.organization)
 AND c.seats<=(SELECT members FROM plan_limits WHERE name=split_part(c.plan,'_',1))))
 THEN 'submitted' ELSE 'failed' END
 FROM subscriptions s WHERE s.id=$1 AND c.subscription_id=s.id AND c.state='scheduled' AND due<=now()
 RETURNING c.plan,CASE WHEN c.state='submitted' THEN c.price ELSE '' END,c.seats`, c.Sub).Scan(&c.Plan, &c.Price, &c.Seats)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return PlanChange{}, nil
	}
	return
}

// RejectChange only marks a definite provider rejection. Unknown outcomes stay
// submitted so a timeout cannot cause an automatic second billing request.
func (m Models) RejectChange(ctx context.Context, c PlanChange) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, e := m.DB.ExecContext(ctx, "UPDATE plan_changes SET state='failed' WHERE subscription_id=$1 AND state='submitted' AND price=$2 AND seats=$3", c.Sub, c.Price, c.Seats)
	return e
}

// SubmitChange reserves capacity before network I/O. Keep an ambiguous result
// submitted until a matching provider snapshot or explicit review.
func (m Models) SubmitChange(ctx context.Context, user, org int64, c PlanChange) error {
	return m.Transaction(ctx, func(tx Models) error {
		if org != 0 {
			if e := tx.BillingOwner(ctx, org, user); e != nil {
				return e
			}
		}
		return requireChanged(tx.Users.DB.ExecContext(ctx, `INSERT INTO plan_changes(subscription_id,plan,price,seats,due,state)
 SELECT id,$4::text,$5::text,$6::int,now(),'submitted' FROM subscriptions
 WHERE user_id=$1 AND organization=$2 AND id=$3 AND status IN ('active','trialing','past_due')
 AND ($2=0 OR ($6::int >= required_seats($2) AND
 $6::int <= (SELECT members FROM plan_limits WHERE name=split_part($4,'_',1))))
 ON CONFLICT(subscription_id) DO UPDATE SET plan=excluded.plan, price=excluded.price, seats=excluded.seats,
 due=excluded.due, state='submitted', automatic=false WHERE plan_changes.state='failed'`, user, org, c.Sub, c.Plan, c.Price, c.Seats))
	})
}

func (m Models) ChangeHistory(ctx context.Context, user, org, before int64) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT coalesce(json_agg(row),'[]') FROM
 (SELECT c.id,c.subscription_id,c.plan,c.seats,c.due AS effective_at,c.state,c.automatic,c.recorded_at
 FROM change_history c JOIN subscriptions s ON c.subscription_id=s.id
 WHERE s.user_id=$1 AND s.organization=$2 AND ($3::bigint=0 OR c.id<$3)
 ORDER BY c.id DESC LIMIT 100) row`, user, org, before).Scan(&out)
	return out, err
}
