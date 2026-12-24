package data

import (
	"context"
	"database/sql"
	"encoding/json"
)

func (m Models) TeamList(ctx context.Context, org, before int64, kind string, out *json.RawMessage, next *int64) error {
	var q string
	switch kind {
	case "members":
		q = "SELECT user_id AS id,name,coalesce(custom_role,role) AS role FROM members JOIN users ON id=user_id WHERE org_id=$1 AND ($2::bigint=0 OR user_id<$2) ORDER BY user_id DESC"
	case "invites":
		q = "SELECT id,email,expiry,role FROM invitations WHERE org_id=$1 AND expiry>now() AND ($2::bigint=0 OR id<$2) ORDER BY id DESC"
	case "audit":
		q = "SELECT id,actor,action,created_at FROM org_events WHERE org_id=$1 AND ($2::bigint=0 OR id<$2) ORDER BY id DESC"
	default:
		return ErrRecordNotFound
	}
	return m.orgPage(ctx, q, org, before, out, next)
}
func (m Models) OrgEvent(ctx context.Context, org, user int64, action string) error {
	_, err := m.Users.DB.ExecContext(ctx, "INSERT INTO org_events(org_id,actor,action) VALUES($1,$2,$3)", org, user, action)
	return err
}
func (m Models) ChangeTeam(ctx context.Context, org, target int64, action, name string, write bool) error {
	db := m.Users.DB
	var res sql.Result
	var err error
	switch action {
	case "revoke":
		res, err = db.ExecContext(ctx, "DELETE FROM invitations WHERE org_id=$1 AND id=$2", org, target)
	case "role":
		res, err = db.ExecContext(ctx, "INSERT INTO org_roles VALUES($1,$2,$3) ON CONFLICT(org_id,name) DO UPDATE SET can_write=$3", org, name, write)
	case "assign":
		res, err = db.ExecContext(ctx, `UPDATE members SET custom_role=CASE WHEN $3 IN ('reader','editor') THEN NULL ELSE $3 END,role=CASE WHEN $3='editor' THEN 'editor' ELSE 'reader' END WHERE org_id=$1 AND user_id=$2 AND role<>'owner' AND ($3 IN ('reader','editor') OR EXISTS(SELECT FROM org_roles WHERE org_id=$1 AND name=$3))`, org, target, name)
	case "transfer":
		if _, err = db.ExecContext(ctx, "UPDATE members SET role='editor' WHERE org_id=$1 AND role='owner'", org); err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "UPDATE members SET role='owner',custom_role=NULL WHERE org_id=$1 AND user_id=$2", org, target); err != nil {
			return err
		}
		res, err = db.ExecContext(ctx, `UPDATE organizations SET owner_id=$2 WHERE id=$1 AND EXISTS(SELECT FROM members JOIN users ON users.id=user_id WHERE org_id=$1 AND user_id=$2 AND role='owner' AND activated AND deleted_at IS NULL AND (suspended_until IS NULL OR suspended_until<=now()))`, org, target)
	default:
		return ErrRecordNotFound
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if n == 0 && err == nil {
		return ErrRecordNotFound
	}
	return err
}
func (m Models) CanRelease(ctx context.Context, id int64) error {
	if _, err := m.Users.DB.ExecContext(ctx, "SELECT id FROM organizations WHERE id=$1 FOR NO KEY UPDATE", id); err != nil {
		return err
	}
	var locked bool
	err := m.Users.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM subscriptions WHERE organization=$1 AND status<>'canceled') OR EXISTS(SELECT FROM checkout_scopes s JOIN billing_accounts b ON b.attempt=s.attempt WHERE s.organization=$1 AND b.reserved_until>now())`, id).Scan(&locked)
	if err == nil && locked {
		return ErrEditConflict
	}
	return err
}

// RequestSeat runs in the invite transaction. Retry the same invitation after
// Paddle confirms capacity. Expiry or revocation clears the reservation.
func (m Models) RequestSeat(ctx context.Context, org int64, email string) (bool, error) {
	db := m.Users.DB
	var owner int64
	if err := db.QueryRowContext(ctx, "SELECT owner_id FROM organizations WHERE id=$1 FOR NO KEY UPDATE", org).Scan(&owner); err != nil {
		return false, err
	}
	var requested bool
	err := db.QueryRowContext(ctx, "SELECT seat_requested FROM invitations WHERE org_id=$1 AND email=$2 AND expiry>now() FOR UPDATE", org, email).Scan(&requested)
	if err != nil {
		return false, err
	}
	var seats, limit, needed int
	var busy bool
	err = db.QueryRowContext(ctx, `SELECT s.seats,least(p.members,1000),required_seats($1),
 EXISTS(SELECT FROM plan_changes WHERE subscription_id=s.id)
 FROM subscriptions s JOIN plan_limits p ON p.name=s.tier WHERE organization=$1 AND user_id=$2
 AND auto_seats AND status='active' AND valid_until>now() AND provider_price IS NOT NULL
 AND tier IN ('business','enterprise') ORDER BY occurred_at DESC LIMIT 1`, org, owner).Scan(&seats, &limit, &needed, &busy)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if requested {
		return needed > seats, nil
	}
	if needed < seats {
		return false, nil
	}
	if busy || needed >= limit {
		return false, ErrEditConflict
	}
	_, err = db.ExecContext(ctx, "UPDATE invitations SET seat_requested=true WHERE org_id=$1 AND email=$2", org, email)
	return true, err
}
