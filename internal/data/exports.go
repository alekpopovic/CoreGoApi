package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func (m Models) RequestExport(ctx context.Context, owner int64) (id int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		if _, e := db.ExecContext(ctx, "DELETE FROM exports WHERE owner=$1 AND NOT done AND expires<=now()", owner); e != nil {
			return e
		}
		return db.QueryRowContext(ctx, `INSERT INTO exports(owner,high_water,profile)
SELECT id,coalesce((SELECT max(id) FROM login_history WHERE user_id=$1),0),jsonb_build_object('name',name,'email',email,'settings',settings,'consents',coalesce((SELECT jsonb_agg(t) FROM (SELECT DISTINCT ON(purpose) purpose,granted,policy_version,created_at FROM consent_events WHERE account=$1 ORDER BY purpose,id DESC)t),'[]')) FROM users WHERE id=$1
ON CONFLICT(owner) WHERE NOT done DO UPDATE SET owner=excluded.owner RETURNING id`, owner).Scan(&id)
	})
	return
}
func (m Models) ExportPart(ctx context.Context, owner, id int64, part int) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT jsonb_build_object('done',done,'parts',parts,'expires',expires,'profile',profile,'logins',p.payload)
FROM exports e LEFT JOIN export_parts p ON e.id=p.export_id AND p.part=$3
WHERE e.id=$1 AND owner=$2 AND expires>now() AND ($3=0 OR p.part IS NOT NULL)`, id, owner, part).Scan(&out)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRecordNotFound
	}
	return out, err
}
func (m Models) BuildExport(ctx context.Context) error {
	return m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		var id, owner, after, maxID int64
		var part int
		err := db.QueryRowContext(ctx, "SELECT id,owner,cursor_id,high_water,parts+1 FROM exports WHERE NOT done AND expires>now() ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&id, &owner, &after, &maxID, &part)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var next int64
		var n int
		var b []byte
		err = db.QueryRowContext(ctx, `SELECT coalesce(max(id),0),count(*),coalesce(jsonb_agg(t ORDER BY id),'[]') FROM (SELECT id,device,created_at FROM login_history WHERE user_id=$1 AND id>$2 AND id<=$3 ORDER BY id LIMIT 500)t`, owner, after, maxID).Scan(&next, &n, &b)
		if err != nil {
			return err
		}
		if n > 0 {
			if _, err = db.ExecContext(ctx, "INSERT INTO export_parts VALUES($1,$2,$3)", id, part, string(b)); err != nil {
				return err
			}
		} else {
			part--
		}
		_, err = db.ExecContext(ctx, "UPDATE exports SET cursor_id=$2,parts=$3,done=$4 WHERE id=$1", id, next, part, n < 500 || next >= maxID)
		return err
	})
}
