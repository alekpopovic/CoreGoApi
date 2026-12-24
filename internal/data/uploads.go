package data

import (
	"context"
	"time"
)

// ReserveObject records an orphan candidate before any bytes can reach storage.
func (m Models) ReserveObject(ctx context.Context, id string, owner int64, stage bool) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, "INSERT INTO upload_reservations(object_id,owner_id,staging) VALUES($1,$2,$3)", id, owner, stage)
	return err
}
func (m Models) ConsumeStage(ctx context.Context, id string, owner int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := m.DB.ExecContext(ctx, "UPDATE upload_reservations SET consumed=true WHERE object_id=$1 AND owner_id=$2 AND staging AND NOT consumed AND due>now()", id, owner)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrRecordNotFound
	}
	return nil
}

type AbandonedObject struct {
	ID      string
	Owner   int64
	Staging bool
}

func (m Models) ClaimObject(ctx context.Context) (o AbandonedObject, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `WITH old AS (SELECT object_id FROM upload_reservations WHERE due<=now()
 ORDER BY due LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE upload_reservations r SET due=now()+interval '5 minutes',consumed=true FROM old
 WHERE r.object_id=old.object_id RETURNING r.object_id,r.owner_id,r.staging`).Scan(&o.ID, &o.Owner, &o.Staging)
	return
}
func (m Models) ForgetObject(ctx context.Context, id string, consumed bool) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := m.Users.DB.ExecContext(ctx, "DELETE FROM upload_reservations WHERE object_id=$1 AND consumed=$2 AND (NOT staging OR $2)", id, consumed)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrEditConflict
	}
	return nil
}
