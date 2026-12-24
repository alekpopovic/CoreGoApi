package server

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"api.codepop.co.rs/internal/config"
	"go.opentelemetry.io/otel"
)

func TestStartupRejectsUnavailableDependencies(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var c config.Config
	t.Setenv("REDIS_URL", "invalid")
	if Run(c, nil, logger, nil) == nil {
		t.Fatal("invalid cache accepted")
	}
	t.Setenv("REDIS_URL", "")
	c.Port = -1
	if Run(c, nil, logger, nil) == nil {
		t.Fatal("invalid listener accepted")
	}
}

func TestServeShutdownAndTraceFlush(t *testing.T) {
	f := setup(t)
	previous := otel.GetTracerProvider()
	defer otel.SetTracerProvider(previous)
	var exports atomic.Int32
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/traces" {
			t.Error("invalid export path")
		}
		n, e := io.Copy(io.Discard, r.Body)
		if e != nil || n == 0 {
			t.Error("missing spans")
		}
		exports.Add(1)
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(200)
	}))
	defer collector.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", collector.URL+"/v1/traces")
	t.Setenv("EXTERNAL_WORKER", "true")
	f.configuration.Tracing = true
	flush, e := f.startTracing()
	if e != nil {
		t.Fatal(e)
	}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- f.serveListener(ctx, listener) }()
	client := http.Client{Timeout: 3 * time.Second}
	for _, want := range []int{200, 503} {
		if want == 503 {
			if err := f.models.DB.Close(); err != nil {
				t.Fatal(err)
			}
		}
		r, e := client.Get("http://" + listener.Addr().String() + "/readyz")
		if e != nil {
			t.Fatal(e)
		}
		_ = r.Body.Close()
		if r.StatusCode != want || r.Header.Get("X-Request-Id") == "" {
			t.Error(r.StatusCode)
		}
	}
	cancel()
	select {
	case e := <-done:
		if e != nil {
			t.Error(e)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("shutdown stuck")
	}
	flush()
	if exports.Load() == 0 || f.metrics.errors.Load() != 1 {
		t.Fatal("missing telemetry")
	}
}
