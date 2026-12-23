package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func (m Models) Devices(ctx context.Context, u *User, id int64, label, secret string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	var err error
	switch {
	case secret != "":
		hash := sha256.Sum256([]byte(secret))
		err = m.DB.QueryRowContext(ctx, "INSERT INTO trusted_devices(owner,version,label,digest) VALUES($1,$2,$3,$4) RETURNING jsonb_build_object('id',id,'expires',expires)", u.ID, u.Version, label, hash[:]).Scan(&out)
	case id > 0:
		err = m.DB.QueryRowContext(ctx, "DELETE FROM trusted_devices WHERE owner=$1 AND id=$2 RETURNING '[]'::jsonb", u.ID, id).Scan(&out)
	default:
		err = m.DB.QueryRowContext(ctx, "SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'label',label,'expires',expires) ORDER BY id DESC),'[]') FROM trusted_devices WHERE owner=$1 AND version=$2 AND expires>now()", u.ID, u.Version).Scan(&out)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRecordNotFound
	}
	return out, err
}
