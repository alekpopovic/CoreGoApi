package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
)

func signedRequest(body string) *http.Request {
	stamp := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte("fixture"))
	_, _ = fmt.Fprintf(mac, "%d:%s", stamp, body)
	r := httptest.NewRequest(http.MethodPost, "/v1/webhooks/paddle", strings.NewReader(body))
	r.Header.Set("Paddle-Signature", fmt.Sprintf("ts=%d;h1=%x", stamp, mac.Sum(nil)))
	return r
}

func TestMalformedEnvelopes(t *testing.T) {
	s := Service{Config: config.Paddle{Secret: "fixture"}}
	for _, body := range []string{`{`, `{}`, `{"event_type":"subscription.created"}`, `{"event_id":"evt_1","event_type":"transaction.updated"}{}`} {
		if err := s.Receive(signedRequest(body)); err != ErrPayload {
			t.Fatal(err)
		}
	}
	e := event{Kind: "subscription.updated"}
	e.Data.Custom.Reference = "ref"
	if err := s.apply(t.Context(), e); err != ErrPayload {
		t.Fatal("missing event metadata", err)
	}
	if err := s.apply(t.Context(), event{Kind: "adjustment.updated"}); err != nil {
		t.Fatal(err)
	}
}

func TestBillingDuringDatabaseOutage(t *testing.T) {
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s := Service{Models: data.NewModels(db), Config: config.Paddle{Secret: "fixture"}, Transport: transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("provider called before durable reservation")
		return nil, io.ErrClosedPipe
	})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	user := &data.User{ID: 1}
	if _, err := s.Checkout(ctx, user); err == nil {
		t.Fatal("unreserved checkout")
	}
	for _, action := range []string{"payments", "invoice", "portal", "cancel", "change"} {
		if _, err := s.Manage(ctx, user, action, "txn_1"); err == nil {
			t.Fatal(action)
		}
	}
	if _, err := s.Manage(ctx, user, "invoice", "invalid"); err != data.ErrRecordNotFound {
		t.Fatal(err)
	}
	if err := s.Receive(signedRequest(`{"event_type":"transaction.updated","event_id":"evt_1"}`)); err == nil {
		t.Fatal("event acknowledged during outage")
	}
	if err := s.Replay(ctx, 1); err == nil {
		t.Fatal("replayed missing event")
	}
	if err := s.Refund(ctx, "txn_1", "test refund", 1); err == nil {
		t.Fatal("unreserved refund")
	}
	s.ByMember = true
	if _, err := s.Checkout(ctx, user); err == nil {
		t.Fatal("missing member count")
	}
	cancel()
	s.Run(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestStopDuringBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	s := Service{Breaker: &ReadBreaker{}, Transport: transport(func(*http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, io.ErrClosedPipe
	})}
	if e := s.call(ctx, "GET", "/transactions", nil, nil); e != ErrProvider || calls != 1 {
		t.Fatal("retried after shutdown")
	}
	for range 5 {
		s.Breaker.record(true)
	}
	if e := s.call(t.Context(), "GET", "/transactions", nil, nil); e != ErrProvider || calls != 1 {
		t.Fatal("open circuit sent request")
	}
}

func TestProviderRequestValidation(t *testing.T) {
	sent := 0
	s := Service{Transport: transport(func(*http.Request) (*http.Response, error) {
		sent++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://example.org/not-followed"}}, Body: http.NoBody}, nil
	})}
	ctx := t.Context()
	if s.once(ctx, "POST", "/transactions", make(chan int), nil) == nil {
		t.Error("unsafe payload accepted")
	}
	if s.once(ctx, "GET", "/%", nil, nil) != ErrProvider {
		t.Error("bad path")
	}
	if sent != 0 {
		t.Fatal("invalid request reached transport")
	}
	if s.once(ctx, "GET", "/transactions", nil, nil) == nil || sent != 1 {
		t.Fatal("redirect followed on read")
	}
	if _, e := s.create(ctx, "account", "attempt"); e == nil || sent != 2 {
		t.Fatal("redirect followed on write")
	}
}

func TestInboxUnavailable(t *testing.T) {
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s := Service{Models: data.NewModels(db)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s.RetryEvents(t.Context(), log)
	if err := s.Dispatch(t.Context()); err == nil {
		t.Fatal("expected database failure")
	}
}
