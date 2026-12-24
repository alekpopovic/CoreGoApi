package data

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

type APIKey struct {
	Scope   string    `json:"scope"`
	ID      int64     `json:"id"`
	Secret  string    `json:"key,omitempty"`
	Expires time.Time `json:"expires"`
}

func (m Models) IssueKey(ctx context.Context, u *User, scope string) (APIKey, error) {
	k := APIKey{Scope: scope, Secret: "cg_" + rand.Text()}
	digest := sha256.Sum256([]byte(k.Secret))
	err := m.Transaction(ctx, func(tx Models) error {
		if err := tx.Users.Lock(ctx, u); err != nil {
			return err
		}
		err := tx.Users.DB.QueryRowContext(ctx, `INSERT INTO api_keys(user_id,version,digest,scope)
SELECT $1::bigint,$2::integer,$3::bytea,$4::text WHERE (SELECT count(*) FROM api_keys WHERE user_id=$1 AND version=$2 AND expires>now())<10 RETURNING id,expires`, u.ID, u.Version, digest[:], scope).Scan(&k.ID, &k.Expires)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEditConflict
		}
		return err
	})
	return k, err
}
func (m Models) Keys(ctx context.Context, u *User) ([]APIKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := m.DB.QueryContext(ctx, "SELECT id,expires,scope FROM api_keys WHERE user_id=$1 AND version=$2 AND expires>now() ORDER BY id", u.ID, u.Version)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	keys := []APIKey{}
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.Expires, &k.Scope); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}
func (m Models) RevokeKey(ctx context.Context, owner, id int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := m.DB.QueryRowContext(ctx, "DELETE FROM api_keys WHERE user_id=$1 AND id=$2 RETURNING id", owner, id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRecordNotFound
	}
	return err
}
func (m Models) MovieReader(ctx context.Context, secret, scope string) (*User, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	digest := sha256.Sum256([]byte(secret))
	u := &User{Activated: true, Permissions: Permissions{"movies:read"}}
	err := m.DB.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN api_keys k ON k.user_id=u.id
 WHERE coalesce((SELECT enabled FROM feature_controls WHERE name='api-keys'),true) AND k.scope IN ('read',$2) AND k.digest=$1 AND k.version=u.version AND k.expires>now() AND u.activated AND u.deleted_at IS NULL AND (u.suspended_until IS NULL OR u.suspended_until<=now())
 AND EXISTS(SELECT 1 FROM permissions p WHERE p.code='movies:read' AND p.id IN (
 SELECT permission_id FROM users_permissions WHERE user_id=u.id UNION SELECT permission_id FROM role_permissions JOIN user_roles USING(role) WHERE user_id=u.id))`, digest[:], scope).Scan(&u.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRecordNotFound
	}
	return u, err
}

func (m Models) RotateKey(ctx context.Context, u *User, id int64) (APIKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	k := APIKey{ID: id, Secret: "cg_" + rand.Text()}
	hash := sha256.Sum256([]byte(k.Secret))
	err := m.DB.QueryRowContext(ctx, "UPDATE api_keys SET digest=$1,expires=now()+interval '30 days' WHERE id=$2 AND user_id=$3 AND version=$4 AND expires>now() RETURNING scope,expires", hash[:], id, u.ID, u.Version).Scan(&k.Scope, &k.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return APIKey{}, ErrRecordNotFound
	}
	return k, err
}

// RotateManagedKey accepts only a live current digest or a pending digest from
// an interrupted publication. Manual revocation and account changes take priority.
func (m Models) RotateManagedKey(ctx context.Context, old, next string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	current := sha256.Sum256([]byte(old))
	replacement := sha256.Sum256([]byte(next))
	var ready bool
	err := m.DB.QueryRowContext(ctx, `WITH changed AS (
 UPDATE api_keys k SET digest=$2,expires=now()+interval '30 days' FROM users u
 WHERE k.digest=$1 AND k.expires>now() AND k.expires<=now()+interval '5 days'
 AND u.id=k.user_id AND u.version=k.version AND u.activated AND u.deleted_at IS NULL
 AND (u.suspended_until IS NULL OR u.suspended_until<=now()) RETURNING k.id)
 SELECT EXISTS(SELECT FROM changed) OR EXISTS(SELECT FROM api_keys WHERE digest=$2 AND expires>now())`, current[:], replacement[:]).Scan(&ready)
	return ready, err
}
