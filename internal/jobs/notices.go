package jobs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	webpush "github.com/SherClockHolmes/webpush-go"
	"go.opentelemetry.io/otel"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
)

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

// DeliverNotice claims at most one notification and reports whether a row was claimed.
func (w Worker) DeliverNotice(ctx context.Context) (claimed bool) {
	ctx, span := otel.Tracer("coregoapi/jobs").Start(ctx, "jobs.DeliverNotice")
	defer span.End()
	var id, user int64
	var channel, message, email, locale string
	var sub []byte
	var enabled, opted bool
	var attempt int
	claim, cancel := context.WithTimeout(ctx, 3*time.Second)
	err := w.Models.DB.QueryRowContext(claim, `WITH job AS (
 UPDATE deliveries SET due=now()+interval '2 minutes'*power(2,attempts)*(1+random()*0.2),attempts=attempts+1
 WHERE id=(SELECT id FROM deliveries WHERE sent IS NULL AND failed_at IS NULL AND due<=now() ORDER BY due,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING *)
 SELECT j.attempts,j.id,n.user_id,j.channel,n.message,u.email,p.push,coalesce(p.email,true),coalesce(u.settings->>'locale',''),coalesce(p.webhook,false) FROM job j JOIN notices n ON n.id=j.notice_id JOIN users u ON u.id=n.user_id LEFT JOIN notification_prefs p ON p.user_id=u.id`).Scan(&attempt, &id, &user, &channel, &message, &email, &sub, &enabled, &locale, &opted)
	cancel()
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
			w.Logger.Error("notification claim failed")
		}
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
			template := "notice.tmpl"
			if locale == "sr" {
				template = "sr_" + template
			}
			err = w.send(ctx, email, template, map[string]string{"Message": message})
		}
	case "push":
		var dest webpush.Subscription
		if json.Unmarshal(sub, &dest) != nil || !ValidEndpoint(dest.Endpoint) {
			return
		}
		res, err = webpush.SendNotificationWithContext(ctx, body, &dest, &webpush.Options{HTTPClient: client, TTL: 600, Subscriber: os.Getenv("VAPID_CONTACT"), VAPIDPublicKey: os.Getenv("VAPID_PUBLIC_KEY"), VAPIDPrivateKey: os.Getenv("VAPID_PRIVATE_KEY")})
	case "integration":
		if !opted {
			reason = ""
			return
		}
		integration, ok := WebhookFor(user)
		if !ok {
			return
		}
		req, e := http.NewRequestWithContext(ctx, "POST", integration.URL, bytes.NewReader(body))
		if e != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		signWebhook(req, body, integration.Secret, time.Now())
		res, err = client.Do(req)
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

type Integration struct{ URL, Secret string }

// Destinations are provisioned per account. HTTP input cannot choose a host.
func WebhookFor(user int64) (Integration, bool) {
	var all map[string]Integration
	if json.Unmarshal([]byte(os.Getenv("GO_API_USER_WEBHOOKS")), &all) != nil {
		return Integration{}, false
	}
	v := all[strconv.FormatInt(user, 10)]
	u, e := url.Parse(v.URL)
	return v, e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && len(v.Secret) >= 32
}
