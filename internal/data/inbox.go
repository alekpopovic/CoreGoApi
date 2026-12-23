package data

import (
	"context"
	"database/sql"
	"time"
)

func (m Models) SaveEvent(ctx context.Context, key, kind string, payload []byte) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var id int64
	e := m.DB.QueryRowContext(ctx, `INSERT INTO paddle_inbox(event_id,kind,payload) VALUES($1,$2,$3)
 ON CONFLICT(event_id) DO UPDATE SET event_id=excluded.event_id RETURNING id`, key, kind, string(payload)).Scan(&id)
	return id, e
}
func (m Models) PendingEvent(ctx context.Context, id int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var payload []byte
	e := m.DB.QueryRowContext(ctx, "SELECT payload FROM paddle_inbox WHERE id=$1", id).Scan(&payload)
	if e == sql.ErrNoRows {
		return nil, ErrRecordNotFound
	}
	return payload, e
}
func (m Models) CompleteEvent(ctx context.Context, id int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, e := m.DB.ExecContext(ctx, "UPDATE paddle_inbox SET processed_at=now(),payload=NULL WHERE id=$1 AND processed_at IS NULL", id)
	return e
}
