package server

import (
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
		if ok {
			return
		}
	}
	t.Fatal("no verified subscription.created event received")
}
