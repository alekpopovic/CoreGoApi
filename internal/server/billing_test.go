package server

import (
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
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
	send(2, "canceled")
	send(1, "active")
	sub, err := f.models.Subscription(t.Context(), id)
	if err != nil || sub.Pro || sub.Status != "canceled" {
		t.Fatal("stale update applied")
	}
}
