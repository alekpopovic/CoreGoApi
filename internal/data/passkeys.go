package data

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	wa "github.com/go-webauthn/webauthn/webauthn"
)

type PasskeyAccount struct {
	*User
	Handle string
	Keys   []wa.Credential
}

func (p PasskeyAccount) WebAuthnID() []byte                   { return []byte(p.Handle) }
func (p PasskeyAccount) WebAuthnName() string                 { return p.Email }
func (p PasskeyAccount) WebAuthnDisplayName() string          { return p.Name }
func (p PasskeyAccount) WebAuthnCredentials() []wa.Credential { return p.Keys }
func (m Models) Passkeys(ctx context.Context, id int64, handle string) (PasskeyAccount, error) {
	p := PasskeyAccount{User: &User{}}
	var raw []byte
	err := m.DB.QueryRowContext(ctx, `SELECT id,name,email,version,passkey_handle::text,coalesce((SELECT jsonb_agg(credential) FROM passkeys WHERE owner=users.id),'[]') FROM users WHERE (($1::bigint>0 AND id=$1) OR ($1=0 AND passkey_handle::text=$2)) AND activated AND deleted_at IS NULL AND (suspended_until IS NULL OR suspended_until<=now())`, id, handle).Scan(&p.ID, &p.Name, &p.Email, &p.Version, &p.Handle, &raw)
	if err != nil {
		return p, err
	}
	p.Activated = true
	return p, json.Unmarshal(raw, &p.Keys)
}
func (m Models) StartCeremony(ctx context.Context, u *User, s *wa.SessionData) (string, error) {
	id := rand.Text()
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	_, err = m.DB.ExecContext(ctx, "INSERT INTO ceremonies(id,owner,version,session) VALUES($1,nullif($2::bigint,0),$3,$4)", id, u.ID, u.Version, string(b))
	return id, err
}
func (m Models) TakeCeremony(ctx context.Context, u *User, id string) (s wa.SessionData, err error) {
	var raw []byte
	err = m.DB.QueryRowContext(ctx, "DELETE FROM ceremonies WHERE id=$1 AND coalesce(owner,0)=$2 AND version=$3 AND expires>now() RETURNING session", id, u.ID, u.Version).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &s)
	}
	return
}
func (m Models) StorePasskey(ctx context.Context, u *User, c *wa.Credential, enroll bool) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return m.Transaction(ctx, func(tx Models) error {
		if e := tx.Users.Lock(ctx, u); e != nil {
			return e
		}
		q := "UPDATE passkeys SET credential=$3 WHERE owner=$1 AND credential_id=$2"
		if enroll {
			q = "INSERT INTO passkeys(owner,credential_id,credential) SELECT $1::bigint,$2::bytea,$3::jsonb WHERE (SELECT count(*) FROM passkeys WHERE owner=$1)<10 ON CONFLICT DO NOTHING"
		}
		res, e := tx.Users.DB.ExecContext(ctx, q, u.ID, c.ID, string(b))
		if e != nil {
			return e
		}
		n, e := res.RowsAffected()
		if n == 0 && e == nil {
			return ErrEditConflict
		}
		return e
	})
}
func (m Models) ManagePasskeys(ctx context.Context, owner, id int64) (json.RawMessage, error) {
	var raw json.RawMessage
	q := "SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'created_at',created_at)),'[]') FROM passkeys WHERE owner=$1 AND id>$2"
	if id > 0 {
		q = "DELETE FROM passkeys WHERE owner=$1 AND id=$2 RETURNING '[]'::jsonb"
	}
	err := m.DB.QueryRowContext(ctx, q, owner, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRecordNotFound
	}
	return raw, err
}
