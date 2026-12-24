package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/config"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestPaddleTeamYear(t *testing.T) {
	a := newReviewOrg(t, "yearly", 2)
	ctx := t.Context()
	svc := billing.Service{Organization: a.org, Models: a.models, Config: config.Paddle{BusinessAnnual: "pri_b", BusinessAnnualRenewal: "pri_br", EnterpriseAnnual: "pri_e", EnterpriseAnnualRenewal: "pri_er"}}
	a.configuration.Paddle = svc.Config
	base := "/v1/me/subscription"
	query := fmt.Sprintf("?organization=%d", a.org)
	for i, tier := range []string{"business", "enterprise"} {
		for j, paid := range []bool{false, true} {
			svc.SkipTrial = paid
			chosen, e := svc.Select(tier+"_annual", "")
			if e != nil || !chosen.ByMember {
				t.Fatal(e)
			}
			want := []string{"pri_b", "pri_br", "pri_e", "pri_er"}[i*2+j]
			if chosen.Config.Price != want {
				t.Fatal("wrong annual price")
			}
			id := "evt_" + want
			at := a.now.Add(time.Duration(1+i*2+j) * time.Minute)
			unit := []int{20000, 50000}[i]
			body := fmt.Sprintf(`{"event_type":"subscription.updated","event_id":%q,"occurred_at":%q,"data":{"id":%q,"status":"active","custom_data":{"corego_ref":%q,"attempt":%q},"items":[{"quantity":2,"price":{"id":%q,"unit_price":{"amount":"%d","currency_code":"USD"}}}],"current_billing_period":{"ends_at":%q}}}`, id, at.Format(time.RFC3339), a.sub, a.ref, a.attempt, want, unit, a.end.Format(time.RFC3339))
			key, e := a.models.SaveEvent(ctx, id, "subscription.updated", []byte(body))
			if e != nil {
				t.Fatal(e)
			}
			if e = svc.Replay(ctx, key); e != nil {
				t.Fatal(e)
			}
			var amount int
			var got string
			if e = a.models.DB.QueryRowContext(ctx, "SELECT tier,annual_minor FROM subscriptions WHERE id=$1", a.sub).Scan(&got, &amount); e != nil || got != tier || amount != 2*unit {
				t.Fatal("annual totals", e)
			}
			if e = chosen.Schedule(ctx, a.u, tier+"_annual", at); e != nil {
				t.Fatal(e)
			}
			sub := a.request("GET", base+query, "", 200)["subscription"].(map[string]any)
			pending := sub["scheduled_plan"].(map[string]any)
			if sub["tier"] != tier || sub["plan"] != tier+"_annual" || pending["plan"] != sub["plan"] || sub["price"] != nil {
				t.Fatal("annual subscription or scheduled plan lost")
			}
			events := a.request("GET", base+"/changes"+query, "", 200)["changes"].([]any)
			if events[0].(map[string]any)["plan"] != sub["plan"] {
				t.Fatal("annual change history")
			}
		}
	}
	a.request("DELETE", base+"/schedule"+query, "", 200)
	a.request("PUT", base+"/auto-seats"+query, `{"enabled":true}`, 200)
	calls := 0
	svc.Transport = sandboxTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	if e := svc.Dispatch(ctx); e != nil || calls != 1 {
		t.Fatal("annual seat limit validation", e)
	}
	events := a.request("GET", base+"/changes"+query, "", 200)["changes"].([]any)
	change := events[0].(map[string]any)
	if change["plan"] != "enterprise_annual" || change["automatic"] != true || change["state"] != "submitted" {
		t.Fatal("annual seat adjustment")
	}
}

func TestAnnualImmediateChange(t *testing.T) {
	a := newReviewOrg(t, "immediateyear", 2)
	svc := a.svc
	svc.Config.EnterpriseAnnualRenewal = "pri_year"
	chosen, err := svc.Select("enterprise_annual", "")
	if err != nil {
		t.Fatal(err)
	}
	chosen.Transport = sandboxTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	if _, err = chosen.Manage(t.Context(), a.u, "change", ""); err != nil {
		t.Fatal(err)
	}
	events := a.request("GET", fmt.Sprintf("/v1/me/subscription/changes?organization=%d", a.org), "", 200)["changes"].([]any)
	if events[0].(map[string]any)["plan"] != "enterprise_annual" {
		t.Fatal("annual plan name missing after immediate change")
	}
}
