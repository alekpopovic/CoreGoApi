package server

import (
	"api.codepop.co.rs/internal/data"
	"testing"
	"time"
)

func TestAccountCommitments(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	email := "commitments@example.org"
	f.register(email)
	f.login(email)
	u, err := f.models.Users.GetByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, attempt, err := f.models.ReserveCheckout(ctx, u, "pri_pro::0", 0)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"current_password":"test-password"}`
	f.request("DELETE", "/v1/me", body, 409)
	end := time.Now().Add(24 * time.Hour)
	for i, status := range []string{"trialing", "active", "past_due", "paused", "canceled"} {
		if err = f.models.ApplySubscription(ctx, ref, "sub_commitments", "evt_commit_"+status, status, "customer", attempt, &end, time.Now().Add(time.Duration(i)*time.Second), data.Pricing{Tier: "pro", Seats: 1, Periods: 12, Amount: "1000", Currency: "USD"}); err != nil {
			t.Fatal(err)
		}
		want := 409
		if status == "canceled" {
			want = 200
		}
		f.request("DELETE", "/v1/me", body, want)
	}
}
