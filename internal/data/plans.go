package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type Limits struct {
	Name          string `json:"name"`
	Organizations int    `json:"organizations"`
	Resources     int    `json:"resources"`
	Members       int    `json:"members"`
	Bytes         int64  `json:"storage_bytes"`
}

func (m Models) Limits(ctx context.Context, owner, org int64) (l Limits, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.Users.DB.QueryRowContext(ctx, `SELECT name,organizations,resources,members,storage_bytes FROM plan_limits WHERE name=coalesce((SELECT tier FROM subscriptions WHERE user_id=$1 AND organization IN (0,$2) AND ((status IN ('active','trialing') AND valid_until>now()) OR (status='past_due' AND grace_until>now())) ORDER BY organization DESC,occurred_at DESC LIMIT 1),'free')`, owner, org).Scan(&l.Name, &l.Organizations, &l.Resources, &l.Members, &l.Bytes)
	return
}
func (m Models) AccountUsage(ctx context.Context, id int64) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.Users.DB.QueryRowContext(ctx, `SELECT jsonb_build_object('storage_bytes',coalesce(sum(coalesce(size_bytes,5242880)),0),'unmeasured_files',count(*) FILTER(WHERE size_bytes IS NULL),'files',count(*),'organizations',(SELECT count(*) FROM organizations WHERE owner_id=$1),'api_keys',(SELECT count(*) FROM api_keys JOIN users ON user_id=users.id WHERE user_id=$1 AND expires>now() AND api_keys.version=users.version)) FROM files WHERE owner=$1`, id).Scan(&out)
	return out, err
}
func (m Models) StoreUpload(ctx context.Context, u *User, size int64, enforce bool, key, mime string, public, remote bool, content []byte, expiry any) error {
	return m.Transaction(ctx, func(tx Models) error {
		if enforce {
			if err := tx.Users.Lock(ctx, u); err != nil {
				return err
			}
			limits, err := tx.Limits(ctx, u.ID, 0)
			if err != nil {
				return err
			}
			var used int64
			if err = tx.Users.DB.QueryRowContext(ctx, "SELECT coalesce(sum(coalesce(size_bytes,5242880)),0) FROM files WHERE owner=$1", u.ID).Scan(&used); err != nil {
				return err
			}
			if used+size > limits.Bytes {
				return ErrEditConflict
			}
		}
		if remote {
			if e := tx.ForgetObject(ctx, key, false); e != nil {
				return e
			}
		}
		_, err := tx.Users.DB.ExecContext(ctx, "INSERT INTO files(id,owner,public,mime,content,remote,expires,size_bytes) VALUES($1,$2,$3,$4,$5,$6,$7,$8)", key, u.ID, public, mime, content, remote, expiry, size)
		return err
	})
}
func (m Models) MemberCapacity(ctx context.Context, id int64, enforce bool) error {
	var owner int64
	if e := m.Users.DB.QueryRowContext(ctx, "SELECT owner_id FROM organizations WHERE id=$1 FOR NO KEY UPDATE", id).Scan(&owner); e != nil {
		return e
	}
	l, e := m.Limits(ctx, owner, id)
	if e != nil {
		return e
	}
	var reserved int
	if e = m.Users.DB.QueryRowContext(ctx, `SELECT coalesce(min(seats),0) FROM (SELECT c.seats FROM checkout_scopes c
 JOIN billing_accounts b ON b.attempt=c.attempt WHERE c.organization=$1 AND b.reserved_until>now()
 UNION ALL SELECT c.seats FROM plan_changes c JOIN subscriptions s ON s.id=c.subscription_id WHERE s.organization=$1 AND c.state IN ('scheduled','submitted')) pending`, id).Scan(&reserved); e != nil {
		return e
	}
	if reserved == 0 && !enforce && l.Name != "business" && l.Name != "enterprise" {
		return nil
	}
	var n int
	if e = m.Users.DB.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE org_id=$1", id).Scan(&n); e != nil {
		return e
	}
	if l.Name == "business" || l.Name == "enterprise" {
		sub, e := m.ScopedSubscription(ctx, owner, id)
		if e != nil {
			return e
		}
		l.Members = min(l.Members, sub.Seats)
	}
	if reserved > 0 && n >= reserved {
		return ErrEditConflict
	}
	if !enforce && l.Name != "business" && l.Name != "enterprise" {
		return nil
	}
	if n >= l.Members {
		return ErrEditConflict
	}
	return nil
}
func (m Models) BillingOwner(ctx context.Context, org, user int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var ok bool
	err := m.Users.DB.QueryRowContext(ctx, "SELECT true FROM organizations WHERE id=$1 AND owner_id=$2 FOR NO KEY UPDATE", org, user).Scan(&ok)
	if err == sql.ErrNoRows {
		return ErrRecordNotFound
	}
	return err
}

func (m Models) BillableMembers(ctx context.Context, owner, org int64, tier string) (int, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var n, limit int
	err := m.DB.QueryRowContext(ctx, `SELECT count(*),p.members
		FROM members m JOIN organizations o ON m.org_id=o.id
		JOIN plan_limits p ON p.name=$3
		WHERE o.id=$1 AND o.owner_id=$2 GROUP BY p.members`, org, owner, tier).Scan(&n, &limit)
	if err == sql.ErrNoRows {
		return 0, 0, ErrRecordNotFound
	}
	return n, limit, err
}

func (m Models) OrganizationUsage(ctx context.Context, owner, org int64) (l Limits, out json.RawMessage, err error) {
	err = m.Transaction(ctx, func(tx Models) error {
		if e := tx.BillingOwner(ctx, org, owner); e != nil {
			return e
		}
		if e := tx.ScopeOrganization(ctx, org); e != nil {
			return e
		}
		var e error
		if l, e = tx.Limits(ctx, owner, org); e != nil {
			return e
		}
		seats := 0
		if l.Name == "business" || l.Name == "enterprise" {
			sub, e := tx.ScopedSubscription(ctx, owner, org)
			if e != nil {
				return e
			}
			seats = sub.Seats
			l.Members = min(l.Members, seats)
		}
		return tx.Users.DB.QueryRowContext(ctx, `SELECT jsonb_build_object('members',(SELECT count(*) FROM members WHERE org_id=$1),'resources',(SELECT count(*) FROM resources WHERE org_id=$1),'seats',$2::int)`, org, seats).Scan(&out)
	})
	return
}
