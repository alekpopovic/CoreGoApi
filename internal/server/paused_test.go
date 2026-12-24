package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/data"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPaddlePaused(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"billing": true}
	f.handler = f.routes()
	f.request("POST", "/v1/me/subscription/pause", "", 401)
	f.request("POST", "/v1/me/subscription/resume", "", 401)
	f.register("paused@example.org")
	f.login("paused@example.org")
	u, err := f.models.Users.GetByEmail(ctx, "paused@example.org")
	if err != nil {
		t.Fatal(err)
	}
	ref, _, attempt, err := f.models.ReserveCheckout(ctx, u, "paused", 0)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	change := "pause"
	svc := billing.Service{Models: f.models, Transport: sandboxTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		out := "{}"
		switch r.Method + " " + r.URL.Path {
		case "GET /customers/ctm_review":
			out = `{"data":{"email":"paused@example.org"}}`
		case "POST /customers/ctm_review/portal-sessions":
			out = `{"data":{"urls":{"general":{"overview":"https://example.org"}}}}`
		case "POST /subscriptions/sub_paused/cancel", "POST /subscriptions/sub_paused/resume":
			if strings.TrimSpace(string(b)) != `{"effective_from":"immediately"}` {
				t.Fatal("timing")
			}
		case "POST /subscriptions/sub_paused/pause":
			if strings.TrimSpace(string(b)) != `{"effective_from":"next_billing_period"}` {
				t.Fatal("pause timing")
			}
		case "GET /subscriptions/sub_paused":
			out = `{"data":{"scheduled_change":{"action":"` + change + `"}}}`
		case "PATCH /subscriptions/sub_paused":
			if change != "cancel" || strings.TrimSpace(string(b)) != `{"scheduled_change":null}` {
				t.Fatal("wrong change cleared")
			}
		default:
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(out))}, nil
	})}
	for i, status := range []string{"paused", "active"} {
		if err = f.models.ApplySubscription(ctx, ref, "sub_paused", "evt_review_"+status, status, "ctm_review", attempt, nil, now.Add(time.Duration(i)*time.Second), data.Pricing{Tier: "pro", Seats: 1}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			f.request("POST", "/v1/me/subscription/pause", "", 409)
			for _, action := range []string{"portal", "resume", "cancel"} {
				if v, e := svc.Manage(ctx, u, action, ""); e != nil || v == "" {
					t.Fatal(action, e)
				}
			}
			f.request("POST", "/v1/me/checkout", "{}", 409)
		} else {
			if _, e := svc.Manage(ctx, u, "pause", ""); e != nil {
				t.Fatal(e)
			}
			f.request("POST", "/v1/me/subscription/resume", "", 409)
			if _, e := svc.Manage(ctx, u, "uncancel", ""); e != data.ErrEditConflict {
				t.Fatal(e)
			}
			change = "cancel"
			if _, e := svc.Manage(ctx, u, "uncancel", ""); e != nil {
				t.Fatal(e)
			}
		}
	}
}

func TestPaddleMutationErrors(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.register("mutation-failure@example.org")
	u, e := f.models.Users.GetByEmail(ctx, "mutation-failure@example.org")
	if e != nil {
		t.Fatal(e)
	}
	ref, _, attempt, e := f.models.ReserveCheckout(ctx, u, "personal", 0)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	apply := func(status string, at time.Time) {
		if err := f.models.ApplySubscription(ctx, ref, "sub_failed_"+status, "evt_failed_"+status, status, "customer", attempt, nil, at, data.Pricing{Tier: "pro", Seats: 1}); err != nil {
			t.Fatal(err)
		}
	}
	svc := billing.Service{Models: f.models, Transport: sandboxTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 422, Body: http.NoBody}, nil
	})}
	apply("paused", now)
	for _, action := range []string{"preview", "change"} {
		if _, e = svc.Manage(ctx, u, action, ""); e != data.ErrEditConflict {
			t.Fatal(action, e)
		}
	}
	apply("active", now.Add(time.Minute))
	// Missing configuration must fail before attempting a Paddle update.
	if _, e = svc.Manage(ctx, u, "change", ""); e != billing.ErrPlan {
		t.Fatal("missing price", e)
	}
	svc.Config.Price = "pri_monthly"
	for _, action := range []string{"uncancel", "change"} {
		if _, e = svc.Manage(ctx, u, action, ""); e != billing.ErrProvider {
			t.Fatal(action, e)
		}
	}
	if e = svc.Refund(ctx, "missing", "reason", u.ID); e != data.ErrEditConflict {
		t.Fatal("missing payment", e)
	}
}
