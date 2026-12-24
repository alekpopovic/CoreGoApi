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

func TestProviderFailureRecovery(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	const email = "provider-errors@example.org"
	f.register(email)
	u, err := f.models.Users.GetByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	var code int
	var result string
	svc := billing.Service{Models: f.models, Config: config.Paddle{Price: "pri_test"}, Discount: "dsc_demo", Transport: sandboxTransport(func(r *http.Request) (*http.Response, error) {
		if code == 0 {
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(result))}, nil
	})}
	if _, err = svc.Checkout(ctx, u); err != billing.ErrProvider {
		t.Fatal(err)
	}
	if _, err = svc.Checkout(ctx, u); err != data.ErrEditConflict {
		t.Fatal("ambiguous checkout was retried", err)
	}
	var ref, attempt string
	if err = f.models.DB.QueryRowContext(ctx, "SELECT reference,attempt FROM billing_accounts WHERE user_id=$1", u.ID).Scan(&ref, &attempt); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err = f.models.Payment(ctx, ref, attempt, "txn_failure", "completed", "USD", "500", "", now); err != nil {
		t.Fatal(err)
	}
	until := now.Add(time.Hour)
	const sub = "sub_failure"
	apply := func(customer string, step int) {
		if err = f.models.ApplySubscription(ctx, ref, sub, fmt.Sprint("evt_failure_", step), "active", customer, attempt, &until, now.Add(time.Duration(step)*time.Second), data.Pricing{Tier: "pro", Seats: 1}); err != nil {
			t.Fatal(err)
		}
	}
	apply("", 1)
	if _, err = svc.Manage(ctx, u, "portal", ""); err != data.ErrRecordNotFound {
		t.Fatal(err)
	}
	apply("ctm_test", 2)
	code = 400
	for _, action := range []string{"invoice", "portal", "preview", "invalid"} {
		if _, err = svc.Manage(ctx, u, action, "txn_failure"); err == nil {
			t.Fatal(action)
		}
	}
	code, result = 200, `{"data":{}}`
	if _, err = svc.Manage(ctx, u, "preview", ""); err != billing.ErrProvider {
		t.Fatal(err)
	}
	if err = svc.RefundItem(ctx, "txn_failure", "fixture", u.ID, "not-an-item", 10); err != billing.ErrPlan {
		t.Fatal(err)
	}
	if err = svc.Refund(ctx, "txn_failure", "fixture", u.ID); err != billing.ErrProvider {
		t.Fatal(err)
	}
	// A malformed response cannot authorize a second POST. Missing or unrelated rows stay unresolved.
	reconcile := func() {
		if _, err = f.models.DB.ExecContext(ctx, "UPDATE refund_requests SET check_after=now()-interval '1 year' WHERE payment='txn_failure'"); err != nil {
			t.Fatal(err)
		}
		svc.Reconcile(ctx, f.logger)
	}
	code = 400
	reconcile()
	code, result = 200, `{"data":[]}`
	reconcile()
	if err = svc.Refund(ctx, "txn_failure", "fixture", u.ID); err != data.ErrEditConflict {
		t.Fatal("refund retried", err)
	}
	var key string
	if err = f.models.DB.QueryRowContext(ctx, "SELECT request_ref FROM refund_requests WHERE payment='txn_failure'").Scan(&key); err != nil {
		t.Fatal(err)
	}
	replay := func(event, body string) error {
		id, e := f.models.SaveEvent(ctx, event, "fixture", []byte(body))
		if e != nil {
			return e
		}
		return svc.Replay(ctx, id)
	}
	if err = replay("evt_refund_replayed", fmt.Sprintf(`{"event_type":"adjustment.updated","occurred_at":"2026-01-01T00:00:00Z","data":{"action":"refund","id":"adj_failure","status":"approved","reason":"fixture [%s]","transaction_id":"txn_failure"}}`, key)); err != nil {
		t.Fatal(err)
	}
	if err = replay("evt_bad_metadata", fmt.Sprintf(`{"event_type":"subscription.updated","data":{"custom_data":{"corego_ref":%q}}}`, ref)); err != billing.ErrPayload {
		t.Fatal(err)
	}
	if err = replay("evt_unknown_price", fmt.Sprintf(`{"event_type":"subscription.updated","event_id":"evt_unknown_price","occurred_at":"%s","data":{"id":"sub_failure","status":"active","custom_data":{"corego_ref":%q},"items":[{},{"price":{"id":"pri_unknown"}}]}}`, now.Add(3*time.Second).Format(time.RFC3339Nano), ref)); err != nil {
		t.Fatal(err)
	}
	s, e := f.models.Subscription(ctx, u.ID)
	if e != nil || s.Status != "unrecognized_plan" || s.Pro {
		t.Fatal("granted unknown plan", e)
	}
}

func TestReconcileCursorSafety(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	exec := func(q string) {
		t.Helper()
		if _, e := f.models.DB.ExecContext(ctx, q); e != nil {
			t.Fatal(e)
		}
	}
	const reset = "UPDATE sync_jobs SET cursor_id='',due=now(),since=NULL,started=NULL WHERE name IN ('transactions','subscriptions')"
	exec(reset)
	defer exec(reset)
	svc := billing.Service{Models: f.models}
	const more = `{"data":[{"id":"sub_cursor"}],"meta":{"pagination":{"has_more":true}}}`
	for i, body := range []string{more, more, `{"data":[{"id":"sub_bad","custom_data":{"corego_ref":"missing"}}]}`, `{"data":[]}`} {
		calls := 0
		svc.Transport = sandboxTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/transactions" {
				return &http.Response{StatusCode: 400, Body: http.NoBody}, nil
			}
			if r.URL.Path != "/subscriptions" {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[]}`))}, nil
			}
			calls++
			if i > 0 && r.URL.Query().Get("after") != "sub_cursor" {
				t.Fatal("skipped cursor after incomplete response")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		exec("UPDATE sync_jobs SET due=now() WHERE name='subscriptions'")
		svc.Reconcile(ctx, f.logger)
		var done bool
		if e := f.models.DB.QueryRowContext(ctx, "SELECT since IS NOT NULL AND started IS NULL AND cursor_id='' FROM sync_jobs WHERE name='subscriptions'").Scan(&done); e != nil || done != (i == 3) || calls != 1 {
			t.Fatal("cursor checkpoint", i, e)
		}
	}
}
