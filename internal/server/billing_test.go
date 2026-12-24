package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPaddleSubscription(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"billing": true}
	f.configuration.Paddle = config.Paddle{Secret: "fixture", Price: "pri_test"}
	f.handler = f.routes()
	f.request("POST", "/v1/me/checkout", "", 401)
	f.request("POST", "/v1/webhooks/paddle", "{}", 401)
	id := f.register("billing@example.org")
	f.login("billing@example.org")
	u, err := f.models.Users.GetByEmail(t.Context(), "billing@example.org")
	if err != nil {
		t.Fatal(err)
	}
	ref, _, attempt, err := f.models.ReserveCheckout(t.Context(), u, "pri_test::0", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, e := f.models.ReserveCheckout(t.Context(), u, "pri_test::0", 0); e != data.ErrEditConflict {
		t.Fatal("duplicate checkout")
	}
	if e := f.models.SaveCheckout(t.Context(), ref, "stale", "https://example.org/wrong"); e != data.ErrEditConflict {
		t.Fatal("stale checkout")
	}
	if err = f.models.Payment(t.Context(), ref, attempt, "txn_fixture", "draft", "USD", "1000", "https://example.org/checkout", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = f.models.SaveCheckout(t.Context(), ref, attempt, "https://example.org/checkout"); err != nil {
		t.Fatal(err)
	}
	f.request("POST", "/v1/me/checkout", "", 200)
	send := func(n int, status string) {
		body := fmt.Sprintf(`{"event_id":"evt_%d","event_type":"subscription.updated","occurred_at":"2026-01-0%dT00:00:00Z","data":{"id":"sub_fixture","status":%q,"custom_data":{"corego_ref":%q},"items":[{"price":{"id":"pri_test"}}],"current_billing_period":{"ends_at":"2099-01-01T00:00:00Z"}}}`, n, n, status, ref)
		stamp := time.Now().Unix()
		mac := hmac.New(sha256.New, []byte("fixture"))
		_, _ = fmt.Fprintf(mac, "%d:%s", stamp, body)
		req := httptest.NewRequest("POST", "/v1/webhooks/paddle", strings.NewReader(body))
		req.Header.Set("Paddle-Signature", fmt.Sprintf("ts=%d;h1=%x", stamp, mac.Sum(nil)))
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	send(1, "active")
	send(1, "active")
	f.request("POST", "/v1/me/checkout", "", 409)
	f.request("GET", "/v1/me/payments", "", 200)
	if len(f.request("GET", "/v1/me/payments?before=txn_fixture", "", 200)["payments"].([]any)) != 0 {
		t.Fatal("cursor repeated payment")
	}
	f.request("GET", "/v1/me/notifications?before=-1", "", 422)
	f.request("GET", "/v1/me/payments/txn_missing", "", 404)
	f.request("PUT", "/v1/me/subscription", `{"plan":"invalid"}`, 422)
	if f.request("GET", "/v1/me/subscription", "", 200)["subscription"].(map[string]any)["pro"] != true {
		t.Fatal("activation failed")
	}
	var count int
	if e := f.models.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM paddle_inbox WHERE event_id='evt_1' AND payload IS NULL AND processed_at IS NOT NULL").Scan(&count); e != nil || count != 1 {
		t.Fatal("webhook deduplication", e)
	}
	send(2, "canceled")
	send(1, "active")
	sub, err := f.models.Subscription(t.Context(), id)
	if err != nil || sub.Pro || sub.Status != "canceled" {
		t.Fatal("stale update applied")
	}
}

type sandboxTransport func(*http.Request) (*http.Response, error)

func (fn sandboxTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestReconcileSandbox(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.register("sync@example.org")
	u, err := f.models.Users.GetByEmail(ctx, "sync@example.org")
	if err != nil {
		t.Fatal(err)
	}
	var ref, attempt string
	var calls int
	s := billing.Service{Models: f.models, Config: config.Paddle{Price: "pri_m", Annual: "pri_a"}}
	s.Transport = sandboxTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 422, Body: http.NoBody}, nil
	})
	if _, e := s.Checkout(ctx, u); e != billing.ErrProvider {
		t.Fatal("expected rejection", e)
	}
	s.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "sandbox-api.paddle.com" {
			t.Fatal("unexpected host")
		}
		var body string
		switch r.Method + " " + r.URL.Path {
		case "GET /adjustments":
			if r.URL.Query().Get("id") != "adj_test" {
				t.Fatal("refund check missing adjustment ID")
			}
			body = `{"data":[{"id":"adj_test","transaction_id":"txn_sync","action":"refund","status":"approved","updated_at":"2026-01-03T00:00:00Z"}]}`
		case "POST /adjustments":
			body = `{"data":{"id":"adj_test","status":"pending_approval","updated_at":"2026-01-02T00:00:00Z"}}`
		case "POST /transactions":
			var input struct {
				Custom map[string]string `json:"custom_data"`
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				t.Fatal("checkout payload")
			}
			ref, attempt = input.Custom["corego_ref"], input.Custom["attempt"]
			body = `{"data":{"checkout":{"url":"https://example.org/checkout"}}}`
		case "GET /transactions":
			if calls > 3 && r.URL.Query().Get("updated_at[GTE]") == "" {
				t.Fatal("missing transaction watermark")
			}
			body = fmt.Sprintf(`{"data":[{"id":"txn_sync","updated_at":"2026-01-01T00:00:00Z","status":"completed","custom_data":{"corego_ref":%q,"attempt":%q},"currency_code":"USD","details":{"totals":{"total":"1000"}}}]}`, ref, attempt)
		case "GET /subscriptions":
			body = fmt.Sprintf(`{"data":[{"id":"sub_sync","updated_at":"2026-01-01T00:00:00Z","status":"active","customer_id":"ctm_sync","custom_data":{"corego_ref":%q,"attempt":%q},"items":[{"price":{"id":"pri_a"}}],"current_billing_period":{"ends_at":"2099-01-01T00:00:00Z"}}]}`, ref, attempt)
		case "GET /transactions/txn_sync/invoice":
			body = `{"data":{"url":"https://example.org/invoice"}}`
		case "GET /customers/ctm_sync":
			body = `{"data":{"email":"sync@example.org"}}`
		case "POST /customers/ctm_sync/portal-sessions":
			body = `{"data":{"urls":{"general":{"overview":"https://example.org/portal"}}}}`
		case "PATCH /subscriptions/sub_sync/preview":
			body = `{"data":{"currency_code":"USD","recurring_transaction_details":{"totals":{"total":"1000"}}}}`
		case "PATCH /subscriptions/sub_sync", "POST /subscriptions/sub_sync/cancel":
			body = "{}"
		default:
			t.Fatal("unexpected operation")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for range 2 {
		if link, e := s.Checkout(ctx, u); e != nil || link == "" {
			t.Fatal(e)
		}
	}
	if err = f.models.ApplySubscription(ctx, ref, "sub_wrong", "evt_wrong", "active", "", "invalid", nil, time.Now(), data.Pricing{}); err != nil {
		t.Fatal(err)
	}
	if sub, e := f.models.Subscription(ctx, u.ID); e != nil || sub.Status != "free" {
		t.Fatal("unknown attempt accepted")
	}
	for range 2 {
		s.Reconcile(ctx, f.logger)
	}
	if calls != 3 {
		t.Fatal("unexpected number of provider calls", calls)
	}
	if _, e := f.models.DB.ExecContext(ctx, "UPDATE sync_jobs SET due=now() WHERE name='transactions'"); e != nil {
		t.Fatal(e)
	}
	s.Reconcile(ctx, f.logger)
	if calls != 4 {
		t.Fatal("missing incremental sync")
	}
	if sub, e := f.models.Subscription(ctx, u.ID); e != nil || !sub.Pro {
		t.Fatal("missing synchronized plan")
	}
	if _, e := s.Manage(ctx, u, "preview", ""); e != nil {
		t.Fatal(e)
	}
	for action, want := range map[string]string{"invoice": "https://example.org/invoice", "portal": "https://example.org/portal", "cancel": "submitted", "change": "submitted"} {
		if got, e := s.Manage(ctx, u, action, "txn_sync"); e != nil || got != want {
			t.Fatal(action, e)
		}
	}
	if e := s.Refund(ctx, "txn_sync", "test refund", u.ID); e != nil {
		t.Fatal(e)
	}
	if e := s.Refund(ctx, "txn_sync", "test refund", u.ID); e != data.ErrEditConflict {
		t.Fatal("duplicate refund")
	}
	before := calls
	s.Reconcile(ctx, f.logger)
	s.Reconcile(ctx, f.logger)
	var state string
	if e := f.models.DB.QueryRowContext(ctx, "SELECT state FROM refund_requests WHERE payment='txn_sync'").Scan(&state); e != nil || state != "approved" || calls != before+1 {
		t.Fatal("refund reconciliation", state, e)
	}
	u.Email = "different@example.org"
	if _, e := s.Manage(ctx, u, "portal", ""); e != data.ErrRecordNotFound {
		t.Fatal("portal identity mismatch")
	}
}

func TestPollingOnlyDisablesWebhook(t *testing.T) {
	a := &application{}
	a.configuration.Features = map[string]bool{"billing": true}
	a.configuration.Environment = "development"
	r := httptest.NewRequest(http.MethodPost, "/v1/webhooks/paddle", strings.NewReader("{}"))
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unexpected webhook response %d", w.Code)
	}
	if err := (billing.Service{}).Receive(r); err != billing.ErrSignature {
		t.Fatal("missing verification key")
	}
}

func TestTeamTrial(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"billing": true, "quotas": true}
	f.configuration.Paddle = config.Paddle{Price: "pri_pro", Business: "pri_business", Enterprise: "pri_enterprise", EnterpriseRenewal: "pri_returning", Secret: "fixture"}
	f.handler = f.routes()
	f.register("trial-member@example.org")
	owner := f.register("trial-owner@example.org")
	f.login("trial-owner@example.org")
	user, err := f.models.Users.GetByEmail(ctx, "trial-owner@example.org")
	if err != nil {
		t.Fatal(err)
	}
	ownerToken := f.bearer
	for _, tc := range []struct {
		tier, amount string
		seats        int
	}{{"business", "2000", 2}, {"enterprise", "5000", 3}} {
		org := int64(f.request("POST", "/v1/organizations", fmt.Sprintf(`{"name":%q}`, tc.tier), 201)["id"].(float64))
		path := fmt.Sprintf("/v1/organizations/%d", org)
		query := fmt.Sprintf("?organization=%d", org)
		f.request("POST", path+"/invitations", `{"email":"trial-member@example.org","role":"reader"}`, 200)
		f.bearer = ""
		f.login("trial-member@example.org")
		f.request("POST", path+"/accept", "", 200)
		f.request("POST", "/v1/me/checkout"+query, `{"plan":"business"}`, 404)
		f.request("GET", "/v1/me/usage"+query, "", 404)
		f.request("GET", "/v1/me/subscription/history"+query, "", 404)
		f.request("POST", "/v1/me/subscription/preview"+query, "{}", 404)
		f.bearer = ownerToken
		for _, seats := range []int{0, 1, 251, 1001} {
			f.request("POST", "/v1/me/checkout"+query, fmt.Sprintf(`{"plan":"business","seats":%d}`, seats), 422)
		}
		service := billing.Service{Models: f.models, Config: f.configuration.Paddle, Organization: org}
		var ref, attempt string
		service.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
			var input struct {
				Items []struct {
					Price    string `json:"price_id"`
					Quantity int
				}
				Custom map[string]string `json:"custom_data"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Items) != 1 || input.Items[0].Price != "pri_"+tc.tier || input.Items[0].Quantity != tc.seats {
				t.Fatal("incorrect tier or quantity", err)
			}
			ref, attempt = input.Custom["corego_ref"], input.Custom["attempt"]
			return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"data":{"checkout":{"url":"https://example.org/checkout"}}}`))}, nil
		})
		selected, err := service.Select(tc.tier, "")
		if err != nil {
			t.Fatal(err)
		}
		if tc.seats == 3 {
			selected.Seats = 3
		}
		if _, err = selected.Checkout(ctx, user); err != nil {
			t.Fatal(err)
		}
		txn := "txn_" + tc.tier
		if err = f.models.Payment(ctx, ref, attempt, txn, "completed", "USD", tc.amount, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		if len(f.request("GET", "/v1/me/payments"+query, "", 200)["payments"].([]any)) != 1 || len(f.request("GET", "/v1/me/payments", "", 200)["payments"].([]any)) != 0 {
			t.Fatal("payment scope")
		}
		f.request("GET", "/v1/me/payments/"+txn, "", 404)
		for i, status := range []string{"trialing", "active", "past_due"} {
			now := time.Now().UTC()
			body := fmt.Sprintf(`{"event_id":"evt_%s_%d","event_type":"subscription.%s","occurred_at":%q,"data":{"id":"sub_%s","status":%q,"custom_data":{"corego_ref":%q,"attempt":%q},"items":[{"quantity":%d,"price":{"id":"pri_%s","unit_price":{"amount":%q,"currency_code":"USD"}}}],"current_billing_period":{"ends_at":%q}}}`, tc.tier, i, []string{"trialing", "activated", "past_due"}[i], now.Add(time.Duration(i)*time.Second).Format(time.RFC3339Nano), tc.tier, status, ref, attempt, tc.seats, tc.tier, tc.amount, now.AddDate(0, 0, 14).Format(time.RFC3339))
			req := httptest.NewRequest("POST", "/v1/webhooks/paddle", strings.NewReader(body))
			mac := hmac.New(sha256.New, []byte("fixture"))
			_, _ = fmt.Fprintf(mac, "%d:%s", now.Unix(), body)
			req.Header.Set("Paddle-Signature", fmt.Sprintf("ts=%d;h1=%x", now.Unix(), mac.Sum(nil)))
			w := httptest.NewRecorder()
			f.handler.ServeHTTP(w, req)
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
			sub, err := f.models.ScopedSubscription(ctx, owner, org)
			if err != nil || sub.Tier != tc.tier || sub.Seats != tc.seats || sub.Status != status || sub.Pro != (status != "past_due") {
				t.Fatal("unexpected team subscription", sub, err)
			}
			if personal, e := f.models.Subscription(ctx, owner); e != nil || personal.Pro {
				t.Fatal("organization subscription applied to personal account", e)
			}
			history := f.request("GET", "/v1/me/subscription/history"+query, "", 200)["history"].([]any)
			if len(history) != i+1 || history[0].(map[string]any)["tier"] != tc.tier {
				t.Fatal("plan history")
			}
			if status == "trialing" {
				stats := f.request("GET", "/v1/me/usage"+query, "", 200)
				if stats["seat_limit_enforced"] != true || stats["usage"].(map[string]any)["seats"] != float64(tc.seats) {
					t.Fatal("seat usage")
				}
				if tc.seats == 2 {
					err = f.models.Transaction(ctx, func(tx data.Models) error { return tx.MemberCapacity(ctx, org, false) })
					if err != data.ErrEditConflict {
						t.Fatal("optional quotas disabled paid limits", err)
					}
				}
				f.request("PUT", "/v1/me/subscription"+query, `{"plan":"enterprise","seats":1}`, 422)
			}
		}
	}
}
