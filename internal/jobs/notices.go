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
	job, err := w.Models.ClaimNotice(ctx)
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
		e := w.Models.FinishNotice(ctx, job, reason)
		if e != nil {
			w.Logger.Error("delivery status update failed", "id", job.ID)
		}
	}()
	if job.Attempt > 5 {
		return
	}
	reason = "invalid destination"
	client := &http.Client{Transport: w.transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var res *http.Response
	body, _ := json.Marshal(map[string]any{"event": job.Event, "message": job.Message, "user_id": job.UserID, "delivery_id": job.ID})
	switch job.Channel {
	case "email":
		if job.EmailEnabled {
			template := "notice.tmpl"
			if job.Locale == "sr" {
				template = "sr_" + template
			}
			err = w.send(ctx, job.Email, template, map[string]string{"Message": job.Message})
		}
	case "push":
		var dest webpush.Subscription
		if json.Unmarshal(job.Push, &dest) != nil || !ValidEndpoint(dest.Endpoint) {
			return
		}
		res, err = webpush.SendNotificationWithContext(ctx, body, &dest, &webpush.Options{HTTPClient: client, TTL: 600, Subscriber: os.Getenv("VAPID_CONTACT"), VAPIDPublicKey: os.Getenv("VAPID_PUBLIC_KEY"), VAPIDPrivateKey: os.Getenv("VAPID_PRIVATE_KEY")})
	case "integration":
		if !job.WebhookEnabled {
			reason = ""
			return
		}
		integration, ok := WebhookFor(job.UserID)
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
