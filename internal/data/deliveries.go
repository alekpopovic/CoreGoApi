package data

import (
	"context"
	"time"
)

func (m Models) RetryDelivery(ctx context.Context, id int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := m.DB.ExecContext(ctx, "UPDATE deliveries SET failed_at=NULL,last_error=NULL,attempts=0,due=now() WHERE id=$1 AND failed_at IS NOT NULL AND sent IS NULL", id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrRecordNotFound
	}
	return err
}
func (m Models) DeliveryCounts(ctx context.Context) (failed, pending int, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, "SELECT count(*) FILTER(WHERE failed_at IS NOT NULL),count(*) FILTER(WHERE failed_at IS NULL) FROM deliveries WHERE sent IS NULL").Scan(&failed, &pending)
	return
}
