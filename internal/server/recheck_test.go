package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/data"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBillingRecheck(t *testing.T) {
	a := newReviewOrg(t, "reviewpayment", 2)
	ctx := t.Context()
	a.configuration.Features["dashboard"] = true
	a.handler = a.routes()
	const path = "/v1/admin/console/review"
	a.request("PUT", path, "{}", 403)
	if err := a.models.Permissions.AddForUser(ctx, a.u.ID, "users:manage"); err != nil {
		t.Fatal(err)
	}
	a.request("PUT", path, "{}", 422)
	a.request("GET", path, "", 200)
	if e := a.models.Payment(ctx, a.ref, a.attempt, "txn_delayed", "paid", "USD", "2500", "", a.now.Add(-time.Hour)); e != nil {
		t.Fatal(e)
	}
	calls := 0
	a.svc.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("unsafe retry")
		}
		calls++
		body := fmt.Sprintf(`{"data":{"id":"txn_delayed","status":"completed","currency_code":"USD","updated_at":%q,"custom_data":{"corego_ref":%q,"attempt":%q},"details":{"totals":{"total":"2500"}}}}`, a.now.Format(time.RFC3339), a.ref, a.attempt)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	rows := a.request("GET", path, "", 200)["rows"].([]any)
	if len(rows) < 1 {
		t.Fatal("missing stale charge")
	}
	if e := a.svc.Recheck(ctx, "payment:txn_delayed"); e != nil {
		t.Fatal(e)
	}
	if e := a.models.ReserveRefund(ctx, "txn_delayed", a.u.ID, "abc", "", 0); e != nil {
		t.Fatal(e)
	}
	a.svc.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Query().Get("transaction_id") != "txn_delayed" {
			t.Fatal("refund mutation")
		}
		body := `{"data":[{"id":"adj_manual","transaction_id":"txn_delayed","action":"refund","status":"approved","updated_at":"2026-01-01T00:00:00Z","reason":"Verified [abc]"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if e := a.svc.Recheck(ctx, "refund:txn_delayed"); e != nil {
		t.Fatal(e)
	}
	if _, _, e := a.models.PendingRefund(ctx, "txn_delayed"); e != data.ErrRecordNotFound {
		t.Fatal("refund still pending", e)
	}
	a.svc.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	if e := a.svc.Recheck(ctx, "plan:"+a.sub); e != billing.ErrProvider {
		t.Fatal(e)
	}
	if e := a.svc.Recheck(ctx, "refund:txn_missing"); e != data.ErrRecordNotFound || calls != 2 {
		t.Fatal(e)
	}
}
