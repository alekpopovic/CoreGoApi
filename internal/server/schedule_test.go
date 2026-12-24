package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestPaddlePlanScheduling(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"billing": true}
	f.configuration.Paddle = config.Paddle{EnterpriseRenewal: "pri_enterprise", BusinessRenewal: "pri_business"}
	f.handler = f.routes()
	const base = "/v1/me/subscription"
	f.request("PUT", base+"/auto-seats", "{}", 401)
	id := f.register("schedule@example.org")
	f.login("schedule@example.org")
	u, e := f.models.Users.GetByEmail(ctx, "schedule@example.org")
	if e != nil {
		t.Fatal(e)
	}
	org := int64(f.request("POST", "/v1/organizations", `{"name":"Schedule"}`, 201)["id"].(float64))
	q := fmt.Sprintf("?organization=%d", org)
	ref, _, attempt, e := f.models.ReserveCheckout(ctx, u, "sub", org)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	end := now.AddDate(0, 1, 0)
	apply := func(event, plan string, seats int, at time.Time) {
		if e := f.models.ApplySubscription(ctx, ref, "sub_schedule", event, "active", "cust", attempt, &end, at, data.Pricing{Tier: plan, Price: "pri_" + plan, Seats: seats}); e != nil {
			t.Fatal(e)
		}
	}
	apply("evt_original", "business", 2, now)
	f.request("PUT", base+q, `{"plan":"enterprise","effective_at":"2020-01-01T00:00:00Z"}`, 422)
	body := fmt.Sprintf(`{"plan":"enterprise","seats":3,"effective_at":%q}`, now.Add(time.Hour).Format(time.RFC3339))
	f.request("PUT", base+q, body, 200)
	sub, e := f.models.ScopedSubscription(ctx, id, org)
	if e != nil || sub.Change == nil {
		t.Fatal("no schedule", e)
	}
	f.request("DELETE", base+"/schedule"+q, "", 200)
	f.request("PUT", base+q, body, 200)
	if _, e = f.models.DB.ExecContext(ctx, "UPDATE plan_changes SET due=now() WHERE subscription_id='sub_schedule'"); e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	svc := billing.Service{Models: f.models, Transport: sandboxTransport(func(r *http.Request) (*http.Response, error) {
		var b struct{ Items []struct{ Quantity int } }
		if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Items) != 1 || r.Method != "PATCH" || r.URL.Path != "/subscriptions/sub_schedule" {
			t.Error("invalid change")
		}
		n := calls.Add(1)
		if n == 1 && b.Items[0].Quantity != 3 || n == 2 && b.Items[0].Quantity != 1 {
			t.Error("seat count")
		}
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- svc.Dispatch(ctx) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("duplicate or missing dispatch", calls.Load())
	}
	apply("evt_changed", "enterprise", 3, now.Add(time.Minute))
	f.request("PUT", base+"/auto-seats"+q, `{"enabled":true}`, 200)
	if err := svc.Dispatch(ctx); err != nil || calls.Load() != 2 {
		t.Fatal("auto seats", err)
	}
	apply("evt_aligned", "enterprise", 1, now.Add(2*time.Minute))
	if err := svc.Dispatch(ctx); err != nil || calls.Load() != 2 {
		t.Fatal("duplicate sync", err)
	}
	f.request("PUT", base+"/auto-seats"+q, `{"enabled":false}`, 200)

	f.request("PUT", base+q, body, 200)
	if _, err := f.models.DB.ExecContext(ctx, "UPDATE plan_changes SET due=now() WHERE subscription_id='sub_schedule'"); err != nil {
		t.Fatal(err)
	}
	svc.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 422, Body: http.NoBody}, nil
	})
	if err := svc.Dispatch(ctx); err != billing.ErrProvider {
		t.Fatal("rejected change", err)
	}
	f.request("DELETE", base+"/schedule"+q, "", 200)
	svc.Organization = org
	svc.ByMember = true
	svc.Config.Price = "pri_business"
	svc.Seats = 9999
	if err := svc.Schedule(ctx, u, "business", now.Add(time.Hour)); err != billing.ErrSeats {
		t.Fatal("over capacity", err)
	}
	svc.ByMember = false
	svc.Organization = 0
	if err := svc.Schedule(ctx, u, "monthly", now.Add(time.Hour)); err != data.ErrRecordNotFound {
		t.Fatal("no subscription", err)
	}
}
