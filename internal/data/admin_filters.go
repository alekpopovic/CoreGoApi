package data

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type AdminFilter struct {
	Label   string `json:"label"`
	Section string `json:"section"`
	Query   string `json:"q"`
	State   string `json:"state"`
	From    string `json:"from"`
	To      string `json:"to"`
}

func (f AdminFilter) Valid() bool {
	if len(f.Query) > 120 || len(f.State) > 32 || len(f.Label) > 64 {
		return false
	}
	for _, v := range []string{f.From, f.To} {
		if v != "" {
			if t, e := time.Parse(time.DateOnly, v); e != nil || t.Year() < 1 {
				return false
			}
		}
	}
	return f.To == "" || f.From <= f.To
}
func (m Models) SaveFilter(ctx context.Context, user int64, f AdminFilter, remove bool) error {
	if strings.TrimSpace(f.Label) == "" || !f.Valid() {
		return ErrEditConflict
	}
	return m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		if remove {
			return requireChanged(db.ExecContext(ctx, "DELETE FROM admin_filters WHERE user_id=$1 AND label=$2", user, f.Label))
		}
		if _, e := db.ExecContext(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", user); e != nil {
			return e
		}
		return requireChanged(db.ExecContext(ctx, `INSERT INTO admin_filters SELECT $1,$2,$3,$4,$5,$6,$7
   WHERE (SELECT count(*) FROM admin_filters WHERE user_id=$1 AND label<>$2)<20
   ON CONFLICT(user_id,label) DO UPDATE SET section=$3,query=$4,state=$5,start_day=$6,end_day=$7`, user, f.Label, f.Section, f.Query, f.State, f.From, f.To))
	})
}
func (m Models) Filters(ctx context.Context, user int64) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	e := m.DB.QueryRowContext(ctx, `SELECT coalesce(json_agg(f),'[]') FROM
 (SELECT label,section,query AS q,state,start_day AS "from",end_day AS "to" FROM admin_filters WHERE user_id=$1 ORDER BY label) f`, user).Scan(&out)
	return out, e
}
