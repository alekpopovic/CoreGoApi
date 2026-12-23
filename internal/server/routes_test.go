package server

import (
	"api.codepop.co.rs/internal/data"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnonymousRoutes(t *testing.T) {
	app := &application{logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	app.configuration.Environment = "test"
	handler := app.routes()

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/v1/healthcheck", http.StatusOK},
		{http.MethodPost, "/v1/admin/deliveries/1/retry", http.StatusUnauthorized},
		{http.MethodGet, "/v1/movies", http.StatusUnauthorized},
		{http.MethodGet, "/v1/movies/1", http.StatusUnauthorized},
		{http.MethodPost, "/v1/movies", http.StatusUnauthorized},
		{http.MethodPatch, "/v1/movies/1", http.StatusUnauthorized},
		{http.MethodDelete, "/v1/movies/1", http.StatusUnauthorized},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d, body = %s", w.Code, tc.want, w.Body)
			}
			if !json.Valid(w.Body.Bytes()) {
				t.Fatalf("invalid JSON response: %s", w.Body)
			}
			if tc.want == http.StatusOK {
				var body struct {
					Status string
					System struct {
						Environment string
						Version     string
					} `json:"system_info"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if body.Status != "available" || body.System.Environment != "test" || body.System.Version != version {
					t.Errorf("unexpected healthcheck: %s", w.Body)
				}
			}
		})
	}
}

func TestLongPassword(t *testing.T) {
	app := &application{logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	w := httptest.NewRecorder()
	app.registerUserHandler(w, httptest.NewRequest("POST", "/v1/users", strings.NewReader(`{"name":"Test","email":"test@example.org","password":"`+strings.Repeat("a", 73)+`"}`)))
	if w.Code != 422 {
		t.Fatalf("expected validation error, got %d", w.Code)
	}
}

func TestProxyAndCORS(t *testing.T) {
	app := &application{}
	app.configuration.Origins = []string{"https://client.example"}
	r := httptest.NewRequest("OPTIONS", "/v1/movies", nil)
	r.Header.Set("X-Real-IP", "203.0.113.9")
	if app.clientIP(r) == "203.0.113.9" {
		t.Fatal("untrusted forwarding header")
	}
	app.configuration.TrustedProxy = app.clientIP(r)
	if app.clientIP(r) != "203.0.113.9" {
		t.Fatal("trusted proxy ignored")
	}
	r.Header.Set("Origin", "https://client.example")
	r.Header.Set("Access-Control-Request-Method", "PATCH")
	w := httptest.NewRecorder()
	app.routes().ServeHTTP(w, r)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != r.Header.Get("Origin") {
		t.Fatal(w.Result().Status)
	}
}

func TestDocsAndErrors(t *testing.T) {
	app := &application{}
	app.configuration.Environment = "development"
	handler := app.routes()
	for _, path := range []string{"/docs", "/openapi.yaml"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatal(path, w.Code)
		}
	}
	app.configuration.Environment = "production"
	w := httptest.NewRecorder()
	app.routes().ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	var result struct{ Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Code != "not_found" || w.Code != 404 {
		t.Fatal(w.Body.String())
	}
}

func TestRejectedRequests(t *testing.T) {
	app := &application{logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	h := app.routes()
	for _, tc := range []struct {
		method, path, body, auth string
		want                     int
	}{
		{"GET", "/unknown", "", "", 404},
		{"POST", "/v1/healthcheck", "", "", 405},
		{"GET", "/v1/me", "", "expired", 401},
		{"GET", "/v1/me", "", "Bearer short", 401},
		{"GET", "/readyz", "", "", 503},
		{"POST", "/v1/tokens/authentication", "{}", "", 422},
		{"POST", "/v1/tokens/refresh", "{}", "", 401},
		{"POST", "/v1/tokens/activation", "{}", "", 422},
		{"POST", "/v1/tokens/password-reset", "{}", "", 422},
		{"PUT", "/v1/users/password", "{}", "", 422},
		{"PUT", "/v1/users/activated", "{}", "", 422},
		{"POST", "/v1/users", "{}", "", 422},
		{"POST", "/v1/users", `{"name":42}`, "", 400},
		{"POST", "/v1/users", `{"unknown":42}`, "", 400},
		{"POST", "/v1/users", "`", "", 400},
		{"POST", "/v1/users", "{}{}", "", 400},
		{"POST", "/v1/users", "", "", 400},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", tc.auth)
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s status %d want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestAuthRateLimit(t *testing.T) {
	app := &application{logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	app.configuration.Limiter.Enabled = true
	app.configuration.Limiter.Burst = 20
	app.configuration.Limiter.RPS = 20
	h := app.routes()
	for i := 0; i < 6; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/users", strings.NewReader("{}")))
		if i == 5 && w.Code != 429 || i < 5 && w.Code != 422 {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
}

func TestSerbianMessages(t *testing.T) {
	h := (&application{}).routes()
	for _, lang := range []string{"sr-Latn-RS", "sr", "en", "sr;q=0,en"} {
		req := httptest.NewRequest("GET", "/v1/movies", nil)
		req.Header.Set("Accept-Language", lang)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 401 || strings.Contains(w.Body.String(), "Prijavite se") != (lang == "sr" || lang == "sr-Latn-RS") {
			t.Error(lang, w.Code)
		}
	}
}

func TestIdentityLimits(t *testing.T) {
	a := &application{}
	a.configuration.Limiter.Enabled = true
	a.configuration.Limiter.Burst = 1
	a.configuration.Limiter.RPS = .01
	h := a.identityLimits(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		id     int64
		key    string
		status int
	}{{1, "first", 204}, {1, "first", 429}, {1, "second", 204}, {1, "", 429}, {2, "", 204}} {
		r := a.contextSetUser(httptest.NewRequest("GET", "/v1/movies", nil), &data.User{ID: tc.id})
		r.Header.Set("X-API-Key", tc.key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatal(w.Code)
		}
	}
}

func TestEndpointCounts(t *testing.T) {
	a := &application{}
	h := a.routes()
	for _, path := range []string{"/v1/movies/42", "/v1/movies/86", "/absent"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	counts := a.metrics.endpoints()
	if counts["GET /v1/movies/:id"] != 2 || len(counts) != 1 {
		t.Fatal(counts)
	}
}

func TestDashboardBrand(t *testing.T) {
	a := &application{}
	a.configuration.Features = map[string]bool{"dashboard": true}
	a.configuration.Brand = "Primer Č"
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<strong>Primer Č</strong>") || strings.Contains(w.Body.String(), "NONCE") {
		t.Fatal("dashboard branding")
	}
}
