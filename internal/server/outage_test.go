package server

import (
	"api.codepop.co.rs/internal/cache"
	"github.com/julienschmidt/httprouter"
	"github.com/redis/go-redis/v9"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSlowRouteAndDatabaseOutage(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"billing": true}
	router := httprouter.New()
	router.HandlerFunc("GET", "/probe/:id", func(w http.ResponseWriter, r *http.Request) {
		if _, err := f.models.DB.ExecContext(r.Context(), "SELECT pg_sleep(0.55)"); err != nil {
			t.Fatal(err)
		}
	})
	f.countRoutes(router).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/probe/sensitive", nil))
	w := httptest.NewRecorder()
	f.scrape(w, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(w.Body.String(), "corego_paddle_stale_collections ") || !strings.Contains(w.Body.String(), `corego_route_slow_sql_total{route="GET /probe/:id"} 1`) || strings.Contains(w.Body.String(), "sensitive") {
		t.Error("expected normalized slow route")
	}
	if e := f.models.DB.Close(); e != nil {
		t.Fatal(e)
	}
	w = httptest.NewRecorder()
	f.scrape(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 503 || w.Body.Len() != 0 {
		t.Error("partial metrics during outage")
	}
	for path, code := range map[string]int{"/livez": 200, "/readyz": 503} {
		w = httptest.NewRecorder()
		f.handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != code {
			t.Error(path, w.Code)
		}
	}
}
func TestRedisOutageFailsClosed(t *testing.T) {
	a := &application{cache: &cache.Store{Client: redis.NewClient(&redis.Options{})}}
	_ = a.cache.Close()
	a.configuration.Limiter.Enabled = true
	w := httptest.NewRecorder()
	a.rateLimit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("bypassed limit") })).ServeHTTP(w, httptest.NewRequest("GET", "/v1/movies", nil))
	if w.Code != 503 {
		t.Error(w.Code)
	}
}
func TestRedisReadiness(t *testing.T) {
	f := setup(t)
	f.cache = &cache.Store{Client: redis.NewClient(&redis.Options{})}
	_ = f.cache.Close()
	f.configuration.Limiter.Enabled = true
	f.configuration.Limiter.RPS = 2
	f.configuration.Limiter.Burst = 10
	h := f.routes()
	for p, code := range map[string]int{"/readyz": 503, "/livez": 200, "/v1/movies": 503} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != code {
			t.Fatal(p, w.Code)
		}
	}
	f.configuration.Limiter.Enabled = false
	w := httptest.NewRecorder()
	f.routes().ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != 200 {
		t.Fatal("optional cache affected readiness")
	}
}
