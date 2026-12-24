package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/data"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRecoverRefund(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.register("refund@example.org")
	u, e := f.models.Users.GetByEmail(ctx, "refund@example.org")
	if e != nil {
		t.Fatal(e)
	}
	ref, _, attempt, e := f.models.ReserveCheckout(ctx, u, "pri::0", 0)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.models.Payment(ctx, ref, attempt, "txn_recover", "completed", "USD", "2000", "", time.Now()); e != nil {
		t.Fatal(e)
	}
	var reason string
	calls, pages := 0, 0
	s := billing.Service{Models: f.models, Transport: sandboxTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			calls++
			var in struct {
				Reason, Type string
				Items        []struct{ Amount string }
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Type != "partial" || len(in.Items) != 1 || in.Items[0].Amount != "100" {
				t.Fatal("partial refund")
			}
			reason = in.Reason
			return nil, io.ErrUnexpectedEOF
		}
		if r.URL.Path != "/adjustments" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[]}`))}, nil
		}
		if r.URL.Query().Get("transaction_id") != "txn_recover" {
			t.Fatal("wrong filter")
		}
		pages++
		body := `{"data":[{},{"action":"refund","id":"adj_other","transaction_id":"txn_recover","updated_at":"2026-01-01T00:00:00Z","status":"rejected"}],"meta":{"pagination":{"has_more":true}}}`
		if pages == 2 {
			if r.URL.Query().Get("after") != "adj_other" {
				t.Fatal("missing adjustment cursor")
			}
			body = fmt.Sprintf(`{"data":[{"action":"refund","id":"adj_match","transaction_id":"txn_recover","reason":%q,"updated_at":"2026-01-02T00:00:00Z","status":"approved"}]}`, reason)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if e = s.RefundItem(ctx, "txn_recover", "test refund", u.ID, "txnitm_test", 100); e != billing.ErrProvider {
		t.Fatal(e)
	}
	s.Reconcile(ctx, f.logger)
	if e = s.Refund(ctx, "txn_recover", "test refund", u.ID); e != data.ErrEditConflict {
		t.Fatal(e)
	}
	var matched bool
	if e = f.models.DB.QueryRowContext(ctx, "SELECT adjustment='adj_match' AND state='approved' FROM refund_requests WHERE payment='txn_recover'").Scan(&matched); e != nil || !matched || calls != 1 || pages != 2 {
		t.Fatal("reconciliation", e)
	}
}
