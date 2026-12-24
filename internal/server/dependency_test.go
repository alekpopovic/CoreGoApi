package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"api.codepop.co.rs/internal/data"
	"github.com/julienschmidt/httprouter"
)

func TestDatabaseUnavailable(t *testing.T) {
	// A closed pool fails deterministically without touching the local development database.
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	a := &application{models: data.NewModels(db), logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.configuration.Features = map[string]bool{"api-keys": true, "billing": true, "quotas": true}
	a.configuration.RPID = "localhost"
	a.configuration.RPOrigin = "http://localhost:4000"
	const email = `{"email":"unavailable@example.invalid"}`
	key := strings.Repeat("x", 26)
	routes := a.routes()
	verify := func(t *testing.T, h http.Handler, r *http.Request) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var body struct{ Code, Error string }
		if w.Code != 500 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Code != "internal_error" || body.Error != "the server encountered a problem and could not process your request" {
			t.Fatalf("expected generic internal error, got %d with code %q", w.Code, body.Code)
		}
	}
	for _, auth := range []string{"X-API-Key", "Authorization"} {
		t.Run(auth, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/v1/movies", nil)
			if auth == "Authorization" {
				r.Header.Set(auth, "Bearer "+key)
			} else {
				r.Header.Set(auth, key)
			}
			verify(t, routes, r)
		})
	}
	for _, item := range []struct{ method, path, body string }{
		{"POST", "/v1/users", `{"name":"Test","email":"unavailable@example.invalid","password":"test-password"}`},
		{"PUT", "/v1/users/activated", fmt.Sprintf(`{"token":%q}`, key)},
		{"PUT", "/v1/users/password", fmt.Sprintf(`{"token":%q,"password":"test-password"}`, key)},
		{"POST", "/v1/tokens/activation", email},
		{"POST", "/v1/tokens/password-reset", email},
		{"POST", "/v1/tokens/authentication", `{"email":"unavailable@example.invalid","password":"test-password"}`},
	} {
		t.Run(item.path, func(t *testing.T) {
			verify(t, routes, httptest.NewRequest(item.method, item.path, strings.NewReader(item.body)))
		})
	}
	// Simulate a pool shutdown between authentication and the handler.
	u := &data.User{ID: 1, Activated: true}
	params := httprouter.Params{{Key: "id", Value: "1"}, {Key: "key", Value: "file"}, {Key: "section", Value: "features"}}
	ctx := context.WithValue(t.Context(), httprouter.ParamsKey, params)
	for _, item := range []struct {
		method, path, body string
		handler            http.HandlerFunc
	}{
		{"GET", "/v1/admin/console/features", "", a.adminSection},
		{"GET", "/v1/me/usage", "", a.usage},
		{"GET", "/v1/me/subscription", "", a.billing},
		{"POST", "/v1/me/keys", "", a.keys},
		{"POST", "/v1/me/passkeys", "{}", a.passkey},
		{"POST", "/v1/files", "%PDF-1.4", a.upload},
		{"GET", "/v1/files/file", "", a.download},
		{"DELETE", "/v1/files/file", "", a.deleteFile},
		{"GET", "/v1/movies", "", a.listMoviesHandler},
		{"POST", "/v1/movies", `{"title":"Test","year":2000,"genres":["drama"]}`, a.createMovieHandler},
		{"GET", "/v1/movies/1", "", a.showMovieHandler},
		{"PATCH", "/v1/movies/1", "{}", a.updateMovieHandler},
		{"DELETE", "/v1/movies/1", "", a.deleteMovieHandler},
	} {
		t.Run(item.method+item.path, func(t *testing.T) {
			r := httptest.NewRequestWithContext(ctx, item.method, item.path, strings.NewReader(item.body))
			verify(t, item.handler, a.contextSetUser(r, u))
		})
	}
	a.configuration.Features["quotas"] = false
	verify(t, http.HandlerFunc(a.usage), a.contextSetUser(httptest.NewRequest("GET", "/v1/me/usage", nil), u))
}
