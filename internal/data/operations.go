package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

func (m Models) SaveFile(ctx context.Context, key string, owner int64, public bool, mime string, content []byte, remote bool, expiry any) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "INSERT INTO files VALUES($1,$2,$3,$4,$5,$6,$7)", key, owner, public, mime, content, remote, expiry)
}
func (m Models) ReadFile(ctx context.Context, key string, owner int64, content *[]byte, mime *string, remote *bool) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "SELECT content,mime,remote FROM files WHERE id=$1 AND owner IS NOT NULL AND (public OR owner=$2) AND (expires IS NULL OR expires>now())", key, owner).Scan(content, mime, remote)
}
func (m Models) RemoveFile(ctx context.Context, key string, owner int64) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "UPDATE files SET owner=NULL WHERE id=$1 AND owner=$2", key, owner)
}
func (models Models) SetStatus(ctx context.Context, id int64, until, deleted *time.Time) error {
	return models.Transaction(ctx, func(m Models) error {
		res, e := m.Users.DB.ExecContext(ctx, "UPDATE users SET suspended_until=$2,deleted_at=$3,version=version+1 WHERE id=$1", id, until, deleted)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrRecordNotFound
		}
		_, e = m.Users.DB.ExecContext(ctx, "DELETE FROM tokens WHERE user_id=$1", id)
		return e
	})
}
func (m Models) ExportProfile(ctx context.Context, id int64, settings *json.RawMessage, history *json.RawMessage) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, `SELECT settings,coalesce((SELECT jsonb_agg(jsonb_build_object('device',device,'at',created_at) ORDER BY id DESC) FROM login_history WHERE user_id=$1),'[]') FROM users WHERE id=$1`, id).Scan(settings, history)
}
func (m Models) SaveSettings(ctx context.Context, id int64, settings string) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "UPDATE users SET settings=$2 WHERE id=$1", id, settings)
}
func (m Models) Notices(ctx context.Context, id int64, records *json.RawMessage) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(item ORDER BY item.id DESC),'[]') FROM (SELECT id,message,created_at FROM notices WHERE user_id=$1 ORDER BY id DESC LIMIT 100) item`, id).Scan(records)
}
func (m Models) SavePreferences(ctx context.Context, id int64, email bool, push any) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "INSERT INTO notification_prefs VALUES($1,$2,$3) ON CONFLICT(user_id) DO UPDATE SET email=$2,push=$3", id, email, push)
}
func (m Models) Audit(ctx context.Context, actor int64, method string, path string, status int) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "INSERT INTO audit_events(actor,method,path,status) VALUES($1,$2,$3,$4)", actor, method, path, status)
}
func (m Models) MailCounts(ctx context.Context, failed *int, queued *int) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "SELECT count(*) FILTER(WHERE failed_at IS NOT NULL),count(*) FILTER(WHERE failed_at IS NULL) FROM mail_jobs").Scan(failed, queued)
}
func (m Models) MFAEnabled(ctx context.Context, id int64, enabled *bool) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "SELECT enabled FROM authenticators WHERE user_id=$1", id).Scan(enabled)
}
func (m Models) SaveState(ctx context.Context, state string, verifier string, nonce string, id any) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "INSERT INTO oauth_states VALUES($1,$2,$3,$4,now()+interval '5 minutes')", state, verifier, nonce, id)
}
func (m Models) ConsumeState(ctx context.Context, state string, verifier *string, nonce *string, id *sql.NullInt64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "DELETE FROM oauth_states WHERE state=$1 AND expiry>now() RETURNING verifier,nonce,user_id", state).Scan(verifier, nonce, id)
}
func (m Models) LinkIdentity(ctx context.Context, issuer string, subject string, id int64) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "INSERT INTO identities VALUES($1,$2,$3) ON CONFLICT DO NOTHING", issuer, subject, id)
}
func (m Models) IdentityEmail(ctx context.Context, issuer string, subject string, email *string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "SELECT email FROM users JOIN identities ON users.id=user_id WHERE issuer=$1 AND subject=$2", issuer, subject).Scan(email)
}
func (m Models) LoginAttempt(ctx context.Context, email string, attempts *int) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, `INSERT INTO login_attempts VALUES(lower($1),now(),1)
 ON CONFLICT(account) DO UPDATE SET attempts=CASE WHEN login_attempts.started<now()-interval '10 minutes' THEN 1 ELSE login_attempts.attempts+1 END,
 started=CASE WHEN login_attempts.started<now()-interval '10 minutes' THEN now() ELSE login_attempts.started END RETURNING attempts`, email).Scan(attempts)
}
func (m Models) RecordLogin(ctx context.Context, id int64, device string) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "INSERT INTO login_history(user_id,device) VALUES($1,$2)", id, device)
}
func (m Models) ClearAttempts(ctx context.Context, email string) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "DELETE FROM login_attempts WHERE account=lower($1)", email)
}
func (models Models) CreateRole(ctx context.Context, name string, permissions []string) error {
	return models.Transaction(ctx, func(tx Models) error {
		result, err := tx.Users.DB.ExecContext(ctx, "INSERT INTO roles VALUES($1) ON CONFLICT DO NOTHING", name)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return ErrEditConflict
		}
		for _, code := range permissions {
			result, err = tx.Users.DB.ExecContext(ctx, "INSERT INTO role_permissions SELECT $1,id FROM permissions WHERE code=$2 ON CONFLICT DO NOTHING", name, code)
			if err != nil {
				return err
			}
			if n, _ := result.RowsAffected(); n == 0 {
				return ErrRole
			}
		}
		return nil
	})
}
func (m Models) RetryMail(ctx context.Context, id int64) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.ExecContext(ctx, "UPDATE mail_jobs SET failed_at=NULL,attempts=0,due=now() WHERE id=$1 AND failed_at IS NOT NULL", id)
}
