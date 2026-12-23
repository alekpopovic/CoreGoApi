package server

import (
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
