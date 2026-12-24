package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// AccountActivity returns a bounded view without device metadata or credentials.
func (m Models) AccountActivity(ctx context.Context, id int64) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT json_build_object('created_at',created_at,'activated',activated,
 'sessions',(SELECT count(distinct session_id) FROM tokens WHERE user_id=u.id AND scope='authentication' AND expiry>now()),
 'organizations',(SELECT count(*) FROM members WHERE user_id=u.id),
 'roles',ARRAY(SELECT role FROM user_roles WHERE user_id=u.id ORDER BY role),
 'logins',ARRAY(SELECT created_at FROM login_history WHERE user_id=u.id ORDER BY id DESC LIMIT 10),
 'activity',coalesce((SELECT json_agg(events) FROM (SELECT method,path,status,created_at FROM audit_events
 WHERE actor=u.id ORDER BY id DESC LIMIT 20) events),'[]')) FROM users u WHERE id=$1`, id).Scan(&out)
	if err == sql.ErrNoRows {
		err = ErrRecordNotFound
	}
	return out, err
}
func (m Models) TeamCapacity(ctx context.Context, id int64) (Limits, json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var owner int64
	err := m.DB.QueryRowContext(ctx, "SELECT owner_id FROM organizations WHERE id=$1", id).Scan(&owner)
	if err == sql.ErrNoRows {
		err = ErrRecordNotFound
	}
	if err != nil {
		return Limits{}, nil, err
	}
	return m.OrganizationUsage(ctx, owner, id)
}
