package data

import (
	"context"
	"crypto/sha256"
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

// LogDevice serializes first-device notifications with the history write.
func (m Models) LogDevice(ctx context.Context, u *User, device, marker string, webhook bool) error {
	return m.Transaction(ctx, func(tx Models) error {
		if e := tx.Users.Lock(ctx, u); e != nil {
			return e
		}
		id := u.ID
		digest := sha256.Sum256([]byte(marker))
		db := tx.Users.DB
		_, err := db.ExecContext(ctx, `WITH created AS (
 INSERT INTO notices(user_id,message)
 SELECT id,CASE WHEN settings->>'locale'='sr' THEN 'Prijava sa novog uređaja' ELSE 'New device sign-in' END FROM users
 WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM trusted_devices WHERE owner=$1 AND digest=$4 AND expires>now() AND version=users.version) AND (NOT EXISTS(SELECT 1 FROM login_history WHERE user_id=$1 AND device=$2) OR EXISTS(SELECT 1 FROM trusted_devices WHERE owner=$1 AND expires>now() AND version=users.version))
 RETURNING id,user_id)
 INSERT INTO deliveries(notice_id,channel)
 SELECT c.id,channel FROM created c LEFT JOIN notification_prefs p USING(user_id)
 CROSS JOIN unnest(ARRAY['email','push','webhook','integration']) channel
 WHERE (channel='email' AND coalesce(p.email,true)) OR (channel='push' AND p.push IS NOT NULL) OR (channel='webhook' AND $3) OR (channel='integration' AND p.webhook)`, id, device, webhook, digest[:])
		if err != nil {
			return err
		}
		if _, err = tx.RecordLogin(ctx, id, device); err != nil {
			return err
		}
		_, err = tx.ClearAttempts(ctx, u.Email)
		return err
	})
}
