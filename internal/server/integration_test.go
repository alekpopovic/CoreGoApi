package server

import (
	"api.codepop.co.rs/internal/jobs"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"api.codepop.co.rs/internal/data"
)

type mailbox chan map[string]any

func (b mailbox) Send(_, _ string, values any) error {
	b <- values.(map[string]any)
	return nil
}
func (b mailbox) token(t *testing.T, key string) string {
	t.Helper()
	select {
	case msg := <-b:
		value, ok := msg[key].(string)
		if !ok {
			t.Fatalf("missing %s", key)
		}
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("mail delivery timed out")
	}
	return ""
}

type fixture struct {
	*application
	*testing.T
	inbox   mailbox
	handler http.Handler
	bearer  string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("run make test-integration")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	box := make(mailbox, 10)
	app := &application{models: data.NewModels(db), mailer: box, logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	t.Cleanup(func() {

		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return &fixture{application: app, T: t, inbox: box, handler: app.routes()}
}
func (f *fixture) request(method, path, body string, status int) map[string]any {
	f.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if f.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+f.bearer)
	}
	f.handler.ServeHTTP(w, r)
	if w.Code != status {
		f.Fatalf("%s %s expected %d, got %d", method, path, status, w.Code)
	}
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		f.Fatal(err)
	}
	return result
}
func (f *fixture) register(email string) int64 {
	f.Helper()
	reg := f.request("POST", "/v1/users", fmt.Sprintf(`{"name":"Test","email":%q,"password":"test-password"}`, email), 201)
	activation := f.delivered(f.T, "activationToken")
	body := fmt.Sprintf(`{"token":%q}`, activation)
	f.request("PUT", "/v1/users/activated", body, 200)
	f.request("PUT", "/v1/users/activated", body, 422)
	return int64(reg["user"].(map[string]any)["id"].(float64))
}
func (f *fixture) login(email string) map[string]any {
	f.Helper()
	result := f.request("POST", "/v1/tokens/authentication", fmt.Sprintf(`{"email":%q,"password":"test-password"}`, email), 201)
	f.bearer = result["authentication_token"].(map[string]any)["token"].(string)
	return result
}
func TestAccountAndMovies(t *testing.T) {
	f := setup(t)
	email := "movies@example.org"
	id := f.register(email)
	f.login(email)
	f.request("GET", "/v1/movies", "", 200)
	body := `{"title":"Test","year":2000,"genres":["drama"]}`
	f.request("POST", "/v1/movies", body, 403)
	if err := f.models.Permissions.AddForUser(t.Context(), id, "movies:write"); err != nil {
		t.Fatal(err)
	}
	result := f.request("POST", "/v1/movies", body, 201)
	path := fmt.Sprintf("/v1/movies/%.0f", result["movie"].(map[string]any)["id"])
	f.request("GET", path, "", 200)
	f.request("PATCH", path, `{"year":2001}`, 200)
	f.request("GET", "/v1/movies?sort=-title&genres=drama", "", 200)
	f.request("GET", "/v1/movies?sort=unknown", "", 422)
	f.request("DELETE", path, "", 200)
	f.request("GET", path, "", 404)
	f.request("POST", "/v1/tokens/password-reset", `{"email":"movies@example.org"}`, 202)
	token := f.delivered(t, "passwordResetToken")
	f.request("PUT", "/v1/users/password", fmt.Sprintf(`{"token":%q,"password":"new-password"}`, token), 200)
	f.request("GET", "/v1/movies", "", 401)
}

func TestCurrentUser(t *testing.T) {
	app := &application{}
	r := app.contextSetUser(httptest.NewRequest("GET", "/", nil), data.AnonymousUser)
	w := httptest.NewRecorder()
	app.currentUserHandler(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}

func TestSessions(t *testing.T) {
	f := setup(t)
	email := "sessions@example.org"
	id := f.register(email)
	login := f.login(email)
	f.request("GET", "/v1/me", "", 200)
	f.request("PATCH", "/v1/me", `{"name":"Updated"}`, 200)
	f.request("GET", "/v1/admin/users", "", 403)
	f.request("GET", "/v1/me/sessions", "", 200)
	old := f.bearer
	refresh := login["refresh_token"].(map[string]any)["token"].(string)
	f.bearer = ""
	body := fmt.Sprintf(`{"refresh_token":%q}`, refresh)
	pair := f.request("POST", "/v1/tokens/refresh", body, 201)
	f.request("POST", "/v1/tokens/refresh", body, 401)
	f.bearer = old
	f.request("GET", "/v1/me", "", 401)
	f.bearer = pair["authentication_token"].(map[string]any)["token"].(string)
	if err := f.models.Permissions.AddForUser(t.Context(), id, "users:manage"); err != nil {
		t.Fatal(err)
	}
	f.request("GET", "/v1/admin/users", "", 200)
	f.request("DELETE", "/v1/tokens/authentication", "", 200)
	f.request("GET", "/v1/me", "", 401)
}

func (f *fixture) delivered(t *testing.T, key string) string {
	t.Helper()
	w := jobs.Worker{Models: f.models, Sender: f.inbox, Logger: f.logger}
	if found, err := w.Deliver(t.Context()); err != nil || !found {
		t.Fatalf("pending email: %v", err)
	}
	return f.inbox.token(t, key)
}

func TestOperations(t *testing.T) {
	f := setup(t)
	f.configuration.MetricsToken = "local-fixture"
	h := f.observed(f.routes())
	for _, tc := range []struct {
		path, key string
		status    int
	}{
		{"/livez", "", 200}, {"/readyz", "", 200}, {"/metrics", "", 401}, {"/metrics", "local-fixture", 200},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", tc.path, nil)
		if tc.key != "" {
			r.Header.Set("Authorization", "Bearer "+tc.key)
		}
		h.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("X-Request-Id") == "" {
			t.Fatal(tc.path, w.Code)
		}
		if tc.key != "" && !strings.Contains(w.Body.String(), "corego_db_connections_open") {
			t.Fatal("missing database metrics")
		}
	}
}
