package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

const ScopeRefresh = "refresh"

type Credentials struct {
	Access    *Token `json:"authentication_token"`
	Refresh   *Token `json:"refresh_token"`
	SessionID int64  `json:"session_id"`
}
type Session struct {
	ID     int64     `json:"id"`
	Expiry time.Time `json:"expiry"`
}

// Issue is called inside a transaction holding the user lock.
func (m TokenModel) Issue(ctx context.Context, id int64) (*Credentials, error) {
	access, err := generateToken(id, 15*time.Minute, ScopeAuthentication)
	if err != nil {
		return nil, err
	}
	refresh, err := generateToken(id, 30*24*time.Hour, ScopeRefresh)
	if err != nil {
		return nil, err
	}
	c := &Credentials{Access: access, Refresh: refresh}
	err = m.DB.QueryRowContext(ctx, `INSERT INTO tokens(hash,user_id,expiry,scope)
 VALUES($1,$2,$3,$4) RETURNING session_id`, access.Hash, id, access.Expiry, access.Scope).Scan(&c.SessionID)
	if err != nil {
		return nil, err
	}
	_, err = m.DB.ExecContext(ctx, `INSERT INTO tokens(hash,user_id,expiry,scope,session_id)
 VALUES($1,$2,$3,$4,$5)`, refresh.Hash, id, refresh.Expiry, refresh.Scope, c.SessionID)
	return c, err
}

func (m TokenModel) Sessions(ctx context.Context, id int64) ([]Session, error) {
	rows, err := m.DB.QueryContext(ctx, `SELECT session_id,max(expiry) FROM tokens
 WHERE user_id=$1 AND scope IN ('authentication','refresh') AND expiry>now()
 GROUP BY session_id ORDER BY session_id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []Session{}
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.Expiry); err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
}

func (m TokenModel) Revoke(ctx context.Context, id, session int64) error {
	result, err := m.DB.ExecContext(ctx, `DELETE FROM tokens WHERE user_id=$1 AND session_id=$2 AND scope IN ('authentication','refresh')`, id, session)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if n == 0 && err == nil {
		return ErrRecordNotFound
	}
	return err
}

func (m TokenModel) RevokeAll(ctx context.Context, id int64) error {
	_, err := m.DB.ExecContext(ctx, `DELETE FROM tokens WHERE user_id=$1 AND scope IN ('authentication','refresh')`, id)
	return err
}

func (m TokenModel) SessionID(ctx context.Context, id int64, scope, plain string) (int64, error) {
	hash := sha256.Sum256([]byte(plain))
	var result int64
	err := m.DB.QueryRowContext(ctx, `SELECT session_id FROM tokens WHERE user_id=$1 AND scope=$2 AND hash=$3 AND expiry>now()`, id, scope, hash[:]).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrRecordNotFound
	}
	return result, err
}

// ReplaceAuthenticator runs under the user lock within the login transaction.
func (m Models) ReplaceAuthenticator(ctx context.Context, id int64, sealed []byte) error {
	_, err := m.Users.DB.ExecContext(ctx, "UPDATE authenticators SET secret=$2 WHERE user_id=$1", id, sealed)
	return err
}
