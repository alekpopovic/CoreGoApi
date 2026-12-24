package data

import (
	"context"
	"encoding/json"
	"time"
)

func (m Models) SecurityNotice(ctx context.Context, id int64, kind string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var en, sr string
	switch kind {
	case "password_changed":
		en, sr = "Your password changed. Review your account activity.", "Lozinka je promenjena. Proverite aktivnost naloga."
	case "failed_signins":
		en, sr = "Repeated failed sign-ins. Check your account activity.", "Više neuspelih prijava. Proverite aktivnost naloga."
	default:
		return ErrRecordNotFound
	}
	_, err := m.Users.DB.ExecContext(ctx, `WITH added AS (
 INSERT INTO notices(user_id,message,event,dedup)
 SELECT id,CASE WHEN settings->>'locale'='sr' THEN $2 ELSE $3 END,$4,
 CASE WHEN $4='failed_signins' THEN 'signins:'||id||':'||floor(extract(epoch FROM now())/600) END
 FROM users WHERE id=$1 ON CONFLICT(dedup) DO NOTHING RETURNING id,user_id)
 INSERT INTO deliveries(notice_id,channel)
 SELECT a.id,channel FROM added a LEFT JOIN notification_prefs p USING(user_id) CROSS JOIN unnest(ARRAY['email','push','integration']) channel
 WHERE (channel='email' AND coalesce(p.email,true)) OR (channel='push' AND p.push IS NOT NULL) OR (channel='integration' AND p.webhook)`, id, sr, en, kind)
	return err
}

func (m Models) SecurityEvents(ctx context.Context, user int64) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out json.RawMessage
	err := m.DB.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(e),'[]') FROM (SELECT id,event,created_at FROM notices WHERE user_id=$1 AND event IN ('new_device','password_changed','failed_signins') ORDER BY id DESC LIMIT 100)e`, user).Scan(&out)
	return out, err
}
