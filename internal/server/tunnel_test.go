package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This opt-in test exposes only a signed simulation receiver on a disposable database.
func TestPaddleTunnel(t *testing.T) {
	dir := os.Getenv("COREGO_SIMULATION_DIR")
	if dir == "" {
		t.Skip("make paddle-tunnel")
	}
	f := setup(t)
	price := os.Getenv("COREGO_CHECKOUT_PRICE")
	tier := os.Getenv("COREGO_CHECKOUT_TIER")
	if tier == "" {
		tier = "business"
	}
	var owner, org int64
	if price != "" {
		if !strings.HasPrefix(price, "pri_") {
			t.Fatal("expected sandbox price")
		}
		switch tier {
		case "business":
			f.configuration.Paddle.Business = price
		case "enterprise":
			f.configuration.Paddle.Enterprise = price
		case "enterprise_annual":
			f.configuration.Paddle.EnterpriseAnnual = price
		case "business_annual":
			f.configuration.Paddle.BusinessAnnual = price
		default:
			t.Fatal("invalid sandbox tier")
		}
		tier = strings.TrimSuffix(tier, "_annual")
		owner = f.register("sandbox-checkout@example.invalid")
		u, e := f.models.Users.GetByEmail(t.Context(), "sandbox-checkout@example.invalid")
		if e != nil {
			t.Fatal(e)
		}
		if e = f.models.CreateOrganization(t.Context(), "Sandbox", owner, &org); e != nil {
			t.Fatal(e)
		}
		if e = f.models.AddOwner(t.Context(), org, owner); e != nil {
			t.Fatal(e)
		}
		ref, _, attempt, e := f.models.ReserveSeats(t.Context(), u, price, org, 1, true)
		if e != nil {
			t.Fatal(e)
		}
		details, _ := json.Marshal(map[string]string{"corego_ref": ref, "attempt": attempt})
		if e = os.WriteFile(filepath.Join(dir, "scope"), details, 0600); e != nil {
			t.Fatal(e)
		}
	}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = listener.Close() }()
	if e = os.WriteFile(filepath.Join(dir, "address"), []byte(listener.Addr().String()), 0600); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(6 * time.Minute)
	var secret []byte
	for len(secret) == 0 && time.Now().Before(deadline) {
		secret, _ = os.ReadFile(filepath.Join(dir, "secret"))
		time.Sleep(200 * time.Millisecond)
	}
	if len(secret) == 0 {
		t.Fatal("missing simulation key")
	}
	f.configuration.Features = map[string]bool{"billing": true}
	f.configuration.Paddle.Secret = strings.TrimSpace(string(secret))
	router := f.routes()
	mux := http.NewServeMux()
	mux.Handle("POST /v1/webhooks/paddle", router)
	server := http.Server{Handler: mux, ReadTimeout: 8 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 10 * time.Second}
	defer func() { _ = server.Close() }()
	ready := make(chan error, 1)
	go func() { ready <- server.Serve(listener) }()
	if e = os.WriteFile(filepath.Join(dir, "ready"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	for time.Now().Before(deadline) {
		select {
		case err := <-ready:
			if !errors.Is(err, http.ErrServerClosed) {
				t.Fatal(err)
			}
			return
		case <-time.After(time.Second):
		}
		var ok bool
		if e = f.models.DB.QueryRowContext(t.Context(), "SELECT EXISTS(SELECT FROM paddle_inbox WHERE processed_at IS NOT NULL AND payload IS NULL AND kind='subscription.created')").Scan(&ok); e != nil {
			t.Fatal(e)
		}
		if ok && price != "" {
			sub, e := f.models.ScopedSubscription(t.Context(), owner, org)
			if e != nil {
				t.Fatal(e)
			}
			if !sub.Pro || sub.Tier != tier || sub.Seats != 1 || sub.Status != "trialing" {
				continue
			}
			payments, e := f.models.Payments(t.Context(), owner, org, "", "")
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(string(payments), "completed") {
				continue
			}
		}
		if ok {
			return
		}
	}
	t.Fatal("no verified subscription.created event received")
}
