package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTeamTrialPendingSeats(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"quotas": true}
	f.register("seats-owner@example.org")
	f.register("seats-member@example.org")
	f.login("seats-owner@example.org")
	u, e := f.models.Users.GetByEmail(ctx, "seats-owner@example.org")
	if e != nil {
		t.Fatal(e)
	}
	org := int64(f.request("POST", "/v1/organizations", `{"name":"Review seats"}`, 201)["id"].(float64))
	path := fmt.Sprintf("/v1/organizations/%d", org)
	f.request("POST", path+"/invitations", `{"email":"seats-member@example.org","role":"reader"}`, 200)
	svc := billing.Service{Models: f.models, Config: config.Paddle{Business: "pri_review"}, Organization: org, Seats: 1, Transport: sandboxTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"data":{"checkout":{"url":"https://example.invalid/"}}}`))}, nil
	})}
	svc, e = svc.Select("business", "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = svc.Checkout(ctx, u); e != nil {
		t.Fatal(e)
	}
	var ref, attempt string
	if e = f.models.DB.QueryRowContext(ctx, "SELECT reference,attempt FROM billing_accounts WHERE user_id=$1", u.ID).Scan(&ref, &attempt); e != nil {
		t.Fatal(e)
	}
	f.bearer = ""
	f.login("seats-member@example.org")
	f.request("POST", path+"/accept", "", 409)
	until := time.Now().Add(14 * 24 * time.Hour)
	e = f.models.ApplySubscription(ctx, ref, "sub_review_seats", "evt_review_seats", "trialing", "cust", attempt, &until, time.Now(), data.Pricing{Tier: "business", Seats: 1})
	if e != nil {
		t.Fatal(e)
	}
	l, _, e := f.models.OrganizationUsage(ctx, u.ID, org)
	if e != nil {
		t.Fatal(e)
	}
	n, _, e := f.models.BillableMembers(ctx, u.ID, org, "business")
	if e != nil || n != 1 || l.Members != 1 {
		t.Fatal(e, n, l.Members)
	}
	f.request("POST", path+"/accept", "", 409)
}
