package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnonymousRoutes(t *testing.T) {
	app := &application{logger: log.New(io.Discard, "", 0)}
	app.configuration.environment = "test"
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
	app := &application{logger: log.New(io.Discard, "", 0)}
	w := httptest.NewRecorder()
	app.registerUserHandler(w, httptest.NewRequest("POST", "/v1/users", strings.NewReader(`{"name":"Test","email":"test@example.org","password":"`+strings.Repeat("a", 73)+`"}`)))
	if w.Code != 422 {
		t.Fatalf("expected validation error, got %d", w.Code)
	}
}
