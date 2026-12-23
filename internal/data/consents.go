package data

import (
	"context"
	"encoding/json"
	"time"
)

type Consent struct {
	Purpose string `json:"purpose"`
	Version string `json:"policy_version"`
	Granted *bool  `json:"granted"`
}

func (m Models) ConsentHistory(ctx context.Context, owner, before int64, in Consent) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	if in.Granted != nil {
		e := m.DB.QueryRowContext(ctx, `WITH added AS (INSERT INTO consent_events(account,purpose,policy_version,granted) VALUES($1,$2,$3,$4) RETURNING id,purpose,policy_version,granted,created_at) SELECT jsonb_agg(added) FROM added`, owner, in.Purpose, in.Version, *in.Granted).Scan(&out)
		return out, e
	}
	e := m.DB.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(t ORDER BY id DESC),'[]') FROM (SELECT id,purpose,policy_version,granted,created_at FROM consent_events WHERE account=$1 AND ($2::bigint=0 OR id<$2) ORDER BY id DESC LIMIT 100)t`, owner, before).Scan(&out)
	return out, e
}
