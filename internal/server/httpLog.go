package server

import (
	"api.codepop.co.rs/internal/database"
	"context"
	"crypto/rand"
	"fmt"
	"github.com/julienschmidt/httprouter"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var limits = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30}

type metrics struct {
	routes, slow          sync.Map
	buckets               [12]atomic.Uint64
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
		traceID := ""
		if app.tracer != nil {
			traced, span := app.startSpan(r)
			defer finishSpan(span, out)
			traceID = span.SpanContext().TraceID().String()
			r = traced
		}
		next.ServeHTTP(out, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
		elapsed := time.Since(start)
		app.metrics.total.Add(1)
		for i, v := range limits {
			if elapsed.Seconds() <= v {
				app.metrics.buckets[i].Add(1)
			}
		}
		if out.status >= 500 {
			app.metrics.errors.Add(1)
		}
		app.metrics.micros.Add(uint64(elapsed.Microseconds()))
		app.logger.Info("http request", "trace_id", traceID, "request_id", id, "method", r.Method, "path", r.URL.Path, "status", out.status, "bytes", out.bytes, "duration_ms", float64(elapsed.Microseconds())/1000)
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
		if app.models.DB != nil {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Second)
			defer cancel()
			actor := app.contextGetUser(r).ID
			if r.Method == "DELETE" && r.URL.Path == "/v1/me" && out.status/100 == 2 {
				actor = 0
			}
			if _, err := app.models.Audit(ctx, actor, r.Method, r.URL.Path, out.status); err != nil {
				app.logger.Error("audit write failed")
			}
		}
		if app.logger != nil {
			app.logger.Info("audit", "actor_id", app.contextGetUser(r).ID, "method", r.Method, "path", r.URL.Path, "status", out.status, "request_id", r.Context().Value(requestIDKey))
		}
	})
}

func (app *application) scrape(w http.ResponseWriter, r *http.Request) {
	stats := app.models.DB.Stats()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	var failed, queued int
	if err := app.models.MailCounts(r.Context(), &failed, &queued); err != nil {
		w.WriteHeader(503)
		return
	}
	dead, pending, err := app.models.DeliveryCounts(r.Context())
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if app.configuration.Features["billing"] {
		stale, exhausted, unresolved, e := app.models.BillingAlerts(r.Context())
		if e != nil {
			w.WriteHeader(503)
			return
		}
		_, _ = fmt.Fprintf(w, "corego_paddle_stale_collections %d\ncorego_paddle_exhausted_events %d\ncorego_paddle_unresolved_changes %d\n", stale, exhausted, unresolved)
	}
	for label, n := range app.metrics.endpoints() {
		_, _ = fmt.Fprintf(w, "corego_route_requests_total{route=%q} %d\n", label, n)
	}
	_, _ = fmt.Fprintf(w, "corego_slow_sql_total %d\n", database.SlowOperations())
	for label, n := range counters(&app.metrics.slow) {
		_, _ = fmt.Fprintf(w, "corego_route_slow_sql_total{route=%q} %d\n", label, n)
	}
	_, _ = fmt.Fprintf(w, "corego_failed_deliveries %d\ncorego_pending_deliveries %d\n", dead, pending)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	_, _ = fmt.Fprintf(w, "corego_failed_jobs %d\ncorego_pending_jobs %d\ncorego_goroutines %d\ncorego_heap_bytes %d\n", failed, queued, runtime.NumGoroutine(), mem.HeapAlloc)
	for i, v := range limits {
		_, _ = fmt.Fprintf(w, "corego_request_duration_seconds_bucket{le=%q} %d\n", fmt.Sprint(v), app.metrics.buckets[i].Load())
	}
	_, _ = fmt.Fprintf(w, "corego_request_duration_seconds_bucket{le=\"+Inf\"} %d\n", app.metrics.total.Load())
	_, _ = fmt.Fprintf(w, `corego_requests_total %d
corego_server_errors_total %d
corego_request_duration_seconds_sum %f
corego_request_duration_seconds_count %d
corego_db_connections_open %d
corego_db_connections_in_use %d
corego_db_wait_total %d
`, app.metrics.total.Load(), app.metrics.errors.Load(), float64(app.metrics.micros.Load())/1e6, app.metrics.total.Load(), stats.OpenConnections, stats.InUse, stats.WaitCount)
}

// Record only matched routes. Discard parameter values to bound metric cardinality.
func (a *application) countRoutes(router *httprouter.Router) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handler, params, _ := router.Lookup(r.Method, r.URL.Path); handler != nil {
			segments := strings.Split(r.URL.Path, "/")
			for i, segment := range segments {
				for _, p := range params {
					if segment == p.Value {
						segments[i] = ":" + p.Key
						break
					}
				}
			}
			label := r.Method + " " + strings.Join(segments, "/")
			raw, _ := a.metrics.routes.LoadOrStore(label, new(atomic.Uint64))
			raw.(*atomic.Uint64).Add(1)
			slow, _ := a.metrics.slow.LoadOrStore(label, new(atomic.Uint64))
			r = r.WithContext(database.WithRoute(r.Context(), label, slow.(*atomic.Uint64)))
		}
		router.ServeHTTP(w, r)
	})
}
func (m *metrics) endpoints() map[string]uint64 {
	return counters(&m.routes)
}
func counters(store *sync.Map) map[string]uint64 {
	out := map[string]uint64{}
	store.Range(func(k, v any) bool { out[k.(string)] = v.(*atomic.Uint64).Load(); return true })
	return out
}
