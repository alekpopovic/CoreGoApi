package data

import (
	"context"
	"time"
)

// Authentication mutations share the caller's transaction and user lock.
func (m UserModel) Authenticator(ctx context.Context, id int64, enabled bool) (secret []byte, last int64, err error) {
	err = m.DB.QueryRowContext(ctx, "SELECT secret,last_step FROM authenticators WHERE user_id=$1 AND enabled=$2", id, enabled).Scan(&secret, &last)
	return
}

func (m UserModel) EnrollAuthenticator(ctx context.Context, id int64, encrypted []byte) error {
	result, err := m.DB.ExecContext(ctx, `INSERT INTO authenticators(user_id,secret) VALUES ($1,$2)
 ON CONFLICT(user_id) DO UPDATE SET secret=EXCLUDED.secret WHERE NOT authenticators.enabled`, id, encrypted)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrEditConflict
	}
	return err
}

func (m UserModel) AcceptStep(ctx context.Context, id, step int64) error {
	_, err := m.DB.ExecContext(ctx, "UPDATE authenticators SET last_step=$2 WHERE user_id=$1", id, step)
	return err
}

func (m UserModel) ConsumeRecovery(ctx context.Context, id int64, hash []byte) error {
	var used int
	return m.DB.QueryRowContext(ctx, "DELETE FROM recovery_codes WHERE user_id=$1 AND hash=$2 RETURNING 1", id, hash).Scan(&used)
}

func (m UserModel) AddRecovery(ctx context.Context, id int64, hash []byte) error {
	_, err := m.DB.ExecContext(ctx, "INSERT INTO recovery_codes VALUES ($1,$2)", id, hash)
	return err
}

func (m UserModel) SetAuthenticator(ctx context.Context, id, step int64, enable bool) error {
	var err error
	if enable {
		_, err = m.DB.ExecContext(ctx, "UPDATE authenticators SET enabled=true,last_step=$2 WHERE user_id=$1", id, step)
	} else {
		_, err = m.DB.ExecContext(ctx, "DELETE FROM authenticators WHERE user_id=$1", id)
	}
	if err != nil {
		return err
	}
	_, err = m.DB.ExecContext(ctx, "UPDATE users SET version=version+1 WHERE id=$1", id)
	return err
}

func (m TokenModel) RefreshDeadline(ctx context.Context, hash []byte) (deadline time.Time, err error) {
	err = m.DB.QueryRowContext(ctx, "SELECT deadline FROM tokens WHERE hash=$1 AND deadline>now()", hash).Scan(&deadline)
	return
}

func (m TokenModel) RecordRotation(ctx context.Context, hash []byte, user, oldSession, newSession int64, deadline time.Time) error {
	if _, err := m.DB.ExecContext(ctx, "UPDATE tokens SET deadline=$1,expiry=least(expiry,$1) WHERE session_id=$2", deadline, newSession); err != nil {
		return err
	}
	if _, err := m.DB.ExecContext(ctx, "UPDATE refresh_history SET session_id=$1 WHERE session_id=$2", newSession, oldSession); err != nil {
		return err
	}
	_, err := m.DB.ExecContext(ctx, "INSERT INTO refresh_history VALUES($1,$2,$3,$4)", hash, user, newSession, deadline)
	return err
}

func (m TokenModel) RevokeReplay(ctx context.Context, hash []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, `DELETE FROM tokens WHERE session_id IN (SELECT session_id FROM refresh_history WHERE hash=$1 AND deadline>now())`, hash)
	return err
}
