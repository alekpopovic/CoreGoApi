package data

import (
	"context"
	"slices"
	"strconv"
	"time"
)

func (m Models) BulkAccounts(ctx context.Context, actor int64, ids []int64, action string) error {
	if len(ids) < 1 || len(ids) > 50 {
		return ErrEditConflict
	}
	var until *time.Time
	switch action {
	case "lock":
		end := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		until = &end
	case "unlock", "revoke":
	default:
		return ErrEditConflict
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return m.Transaction(ctx, func(tx Models) error {
		for i, id := range ids {
			if id < 1 || id == actor || i > 0 && ids[i-1] == id {
				return ErrEditConflict
			}
			res, err := tx.Users.DB.ExecContext(ctx, `UPDATE users SET version=version+1,
 suspended_until=CASE WHEN $2='revoke' THEN suspended_until ELSE $3 END WHERE id=$1 AND deleted_at IS NULL`, id, action, until)
			if e := requireChanged(res, err); e != nil {
				return e
			}
			if e := tx.Tokens.RevokeAll(ctx, id); e != nil {
				return e
			}
			if _, e := tx.Audit(ctx, actor, "PUT", "/v1/admin/users/"+strconv.FormatInt(id, 10)+"/bulk/"+action, 200); e != nil {
				return e
			}
		}
		return nil
	})
}
