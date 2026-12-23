package jobs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	webpush "github.com/SherClockHolmes/webpush-go"
	"net/http"
	"net/url"
	"os"
	"time"
)

func NewDevice(ctx context.Context, db *sql.DB, id int64, device string) error {
	_, err := db.ExecContext(ctx, `WITH created AS (
 INSERT INTO notices(user_id,message)
 SELECT id,CASE WHEN settings->>'locale'='sr' THEN 'Prijava sa novog uređaja' ELSE 'New device sign-in' END FROM users
 WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM login_history WHERE user_id=$1 AND device=$2)
 RETURNING id,user_id)
 INSERT INTO deliveries(notice_id,channel)
 SELECT c.id,channel FROM created c LEFT JOIN notification_prefs p USING(user_id)
 CROSS JOIN unnest(ARRAY['email','push','webhook']) channel
 WHERE (channel='email' AND coalesce(p.email,true)) OR (channel='push' AND p.push IS NOT NULL) OR (channel='webhook' AND $3)`, id, device, os.Getenv("NOTIFICATION_WEBHOOK") != "")
	return err
}
func ValidEndpoint(endpoint string) bool {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Host {
	case "fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com":
		return true
	}
	return false
}
func (w Worker) notice(ctx context.Context) (claimed bool) {
	var id, user int64
	var channel, message, email string
	var sub []byte
	var enabled bool
	var attempt int
	err := w.Models.DB.QueryRowContext(ctx, `WITH job AS (
 UPDATE deliveries SET due=now()+interval '2 minutes'*power(2,attempts),attempts=attempts+1
 WHERE id=(SELECT id FROM deliveries WHERE sent IS NULL AND failed_at IS NULL AND due<=now() ORDER BY due,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING *)
 SELECT j.attempts,j.id,n.user_id,j.channel,n.message,u.email,p.push,coalesce(p.email,true) FROM job j JOIN notices n ON n.id=j.notice_id JOIN users u ON u.id=n.user_id LEFT JOIN notification_prefs p ON p.user_id=u.id`).Scan(&attempt, &id, &user, &channel, &message, &email, &sub, &enabled)
	if err != nil {
		return
	}
	claimed = true
	reason := "attempts exhausted"
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, e := w.Models.DB.ExecContext(ctx, `UPDATE deliveries SET last_error=NULLIF($3,''),sent=CASE WHEN $3='' THEN now() END,
failed_at=CASE WHEN $3<>'' AND attempts>=5 THEN now() END WHERE id=$1 AND attempts=$2 AND sent IS NULL`, id, attempt, reason)
		if e != nil {
			w.Logger.Error("delivery status update failed", "id", id)
		}
	}()
	if attempt > 5 {
		return
	}
	reason = "invalid destination"
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var res *http.Response
	body, _ := json.Marshal(map[string]any{"event": "new_device", "message": message, "user_id": user, "delivery_id": id})
	switch channel {
	case "email":
		if enabled {
			err = w.Sender.Send(email, "notice.tmpl", map[string]string{"Message": message})
		}
	case "push":
		var dest webpush.Subscription
		if json.Unmarshal(sub, &dest) != nil || !ValidEndpoint(dest.Endpoint) {
			return
		}
		res, err = webpush.SendNotificationWithContext(ctx, body, &dest, &webpush.Options{HTTPClient: client, TTL: 600, Subscriber: os.Getenv("VAPID_CONTACT"), VAPIDPublicKey: os.Getenv("VAPID_PUBLIC_KEY"), VAPIDPrivateKey: os.Getenv("VAPID_PRIVATE_KEY")})
	case "webhook":
		req, e := http.NewRequestWithContext(ctx, "POST", os.Getenv("NOTIFICATION_WEBHOOK"), bytes.NewReader(body))
		if e != nil || req.URL.Scheme != "https" {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if secret := os.Getenv("NOTIFICATION_SIGNING_SECRET"); secret != "" {
			signWebhook(req, body, secret, time.Now())
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("NOTIFICATION_SECRET"))
		res, err = client.Do(req)
	}
	reason = "transport failed"
	if res != nil {
		_ = res.Body.Close()
		if res.StatusCode/100 != 2 {
			reason = "provider rejected request"
			return
		}
	}
	if err == nil {
		reason = ""
	}
	return
}
