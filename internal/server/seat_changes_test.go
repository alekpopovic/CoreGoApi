package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"fmt"
	"net/http"
	"testing"
	"time"
)

type reviewOrgCase struct {
	*fixture
	u                       *data.User
	org                     int64
	ref, attempt, sub, path string
	now, end                time.Time
	svc                     billing.Service
}

func newReviewOrg(t *testing.T, name string, seats int) *reviewOrgCase {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"billing": true, "quotas": true}
	f.configuration.Paddle = config.Paddle{Business: "pri_business", BusinessRenewal: "pri_business_renew", EnterpriseRenewal: "pri_enterprise_renew"}
	f.handler = f.routes()
	email := name + "@example.invalid"
	f.register(email)
	f.login(email)
	u, err := f.models.Users.GetByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	org := int64(f.request("POST", "/v1/organizations", fmt.Sprintf(`{"name":%q}`, name), 201)["id"].(float64))
	ref, _, attempt, err := f.models.ReserveSeats(ctx, u, "business", org, seats, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	end := now.Add(24 * time.Hour)
	svc := billing.Service{Organization: org, Models: f.models, Config: f.configuration.Paddle, ByMember: true, Seats: 1, SkipTrial: true}
	svc.Config.Price = svc.Config.BusinessRenewal
	a := &reviewOrgCase{f, u, org, ref, attempt, "sub_" + name, fmt.Sprintf("/v1/organizations/%d", org), now, end, svc}
	a.applyNow("start", "active", seats, 0)
	return a
}
func (a *reviewOrgCase) applyNow(ev, status string, seats int, seconds int) {
	if err := a.models.ApplySubscription(a.Context(), a.ref, a.sub, "evt_"+a.sub+ev, status, "cust", a.attempt, &a.end, a.now.Add(time.Duration(seconds)*time.Second), data.Pricing{Tier: "business", Seats: seats, Price: a.svc.Config.Price}); err != nil {
		a.Fatal(err)
	}
}
func (a *reviewOrgCase) invite(email string) {
	a.request("POST", a.path+"/invitations", fmt.Sprintf(`{"email":%q,"role":"reader"}`, email), 200)
	a.bearer = ""
	a.register(email)
	a.login(email)
}
func TestImmediateSeatReservation(t *testing.T) {
	a := newReviewOrg(t, "immediate", 2)
	ctx := t.Context()
	a.invite("newmember@example.invalid")
	called := false
	a.svc.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "PATCH" {
			t.Fatal(r.Method)
		}
		called = true
		a.request("POST", a.path+"/accept", "", 409)
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	if _, err := a.svc.Manage(ctx, a.u, "change", ""); err != nil || !called {
		t.Fatal(err)
	}
	a.applyNow("lower", "active", 1, 1)
	n, _, err := a.models.BillableMembers(ctx, a.u.ID, a.org, "business")
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.models.ScopedSubscription(ctx, a.u.ID, a.org)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || s.Seats != 1 || len(s.Change) > 0 {
		t.Fatal("capacity not protected")
	}
}
func TestSubmittedPlanConflict(t *testing.T) {
	a := newReviewOrg(t, "pending", 2)
	ctx := t.Context()
	if err := a.models.Schedule(ctx, a.u.ID, a.org, data.PlanChange{Sub: a.sub, Price: "pri_enterprise_renew", Plan: "enterprise", Seats: 3}, a.now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	calls := 0
	a.svc.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	if err := a.svc.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.svc.Manage(ctx, a.u, "change", ""); err != data.ErrEditConflict || calls != 1 {
		t.Fatal("conflicting request", err, calls)
	}
	if err := a.models.Schedule(ctx, a.u.ID, a.org, data.PlanChange{Sub: a.sub, Price: "pri_enterprise_renew", Plan: "enterprise", Seats: 3}, a.now.Add(time.Hour)); err != data.ErrEditConflict {
		t.Fatal(err)
	}
}

func TestChangeHistory(t *testing.T) {
	a := newReviewOrg(t, "historyteam", 2)
	ctx := t.Context()
	path := fmt.Sprintf("/v1/me/subscription/changes?organization=%d", a.org)
	a.request("GET", path+"&before=oops", "", 422)
	if err := a.models.Schedule(ctx, a.u.ID, a.org, data.PlanChange{Sub: a.sub, Plan: "business", Price: a.svc.Config.Price, Seats: 1}, a.now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.models.DueChange(ctx); err != nil {
		t.Fatal(err)
	}
	a.applyNow("confirm", "active", 1, 2)
	events := a.request("GET", path, "", 200)["changes"].([]any)
	if len(events) != 3 {
		t.Fatal(len(events))
	}
	for i, want := range []string{"confirmed", "submitted", "scheduled"} {
		if events[i].(map[string]any)["state"] != want {
			t.Fatal(want)
		}
	}
	cursor := int64(events[1].(map[string]any)["id"].(float64))
	if n := len(a.request("GET", fmt.Sprintf("%s&before=%d", path, cursor), "", 200)["changes"].([]any)); n != 1 {
		t.Fatal(n)
	}
	a.bearer = ""
	a.request("GET", path, "", 401)
	a.register("history-other@example.invalid")
	a.login("history-other@example.invalid")
	a.request("GET", path, "", 404)
}
