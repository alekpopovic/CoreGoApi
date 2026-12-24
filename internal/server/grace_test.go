package server

import (
	"api.codepop.co.rs/internal/data"
	"fmt"
	"testing"
	"time"
)

func TestGraceAndTrial(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	email := "trial-grace@example.org"
	f.register(email)
	f.login(email)
	u, err := f.models.Users.GetByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	org := int64(f.request("POST", "/v1/organizations", `{"name":"Grace"}`, 201)["id"].(float64))
	ref, _, attempt, e := f.models.ReserveCheckout(ctx, u, "selection", org, true)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC().Truncate(time.Second)
	end := now.Add(time.Hour)
	for i, status := range []string{"trialing", "active", "past_due", "past_due", "canceled"} {
		if e = f.models.ApplySubscription(ctx, ref, "sub_grace", fmt.Sprint("grace", i), status, "customer", attempt, &end, now.Add(time.Duration(i)*time.Hour), data.Pricing{Tier: "business", GraceDays: 3, Seats: 3}); e != nil {
			t.Fatal(e)
		}
		s, e := f.models.ScopedSubscription(ctx, u.ID, org)
		if e != nil || s.Pro != (status != "canceled") {
			t.Fatal(s, e)
		}
		if status == "past_due" && (s.Grace == nil || !s.Grace.Equal(now.Add(74*time.Hour))) {
			t.Fatal("grace restarted")
		}
	}
	if _, _, _, e = f.models.ReserveCheckout(ctx, u, "selection", org, true); e != data.ErrTrialUsed {
		t.Fatal("repeat trial", e)
	}
	if _, _, _, e = f.models.ReserveCheckout(ctx, u, "paid", org, false); e != nil {
		t.Fatal(e)
	}
}
