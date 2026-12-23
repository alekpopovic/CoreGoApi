package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

type metrics struct {
	total, errors, micros atomic.Uint64
}
type recordingWriter struct {
	http.ResponseWriter
	status, bytes int
}

func (w *recordingWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *recordingWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *recordingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (app *application) observed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 100 {
			id = rand.Text()
		}
		w.Header().Set("X-Request-Id", id)
		start := time.Now()
		out := &recordingWriter{ResponseWriter: w}
		next.ServeHTTP(out, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
		elapsed := time.Since(start)
		app.metrics.total.Add(1)
		if out.status >= 500 {
			app.metrics.errors.Add(1)
		}
		app.metrics.micros.Add(uint64(elapsed.Microseconds()))
		app.logger.Info("http request", "request_id", id, "method", r.Method, "path", r.URL.Path, "status", out.status, "bytes", out.bytes, "duration_ms", float64(elapsed.Microseconds())/1000)
	})
}

func (app *application) audited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" || !strings.HasPrefix(r.URL.Path, "/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		out := &recordingWriter{ResponseWriter: w}
		next.ServeHTTP(out, r)
		if app.logger != nil {
			app.logger.Info("audit", "actor_id", app.contextGetUser(r).ID, "method", r.Method, "path", r.URL.Path, "status", out.status, "request_id", r.Context().Value(requestIDKey))
		}
	})
}

func (app *application) scrape(w http.ResponseWriter, r *http.Request) {
	stats := app.models.DB.Stats()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = fmt.Fprintf(w, `corego_requests_total %d
corego_server_errors_total %d
corego_request_duration_seconds_sum %f
corego_request_duration_seconds_count %d
corego_db_connections_open %d
corego_db_connections_in_use %d
corego_db_wait_total %d
`, app.metrics.total.Load(), app.metrics.errors.Load(), float64(app.metrics.micros.Load())/1e6, app.metrics.total.Load(), stats.OpenConnections, stats.InUse, stats.WaitCount)
}
