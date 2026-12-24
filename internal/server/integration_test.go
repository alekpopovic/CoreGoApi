package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/database"
	"api.codepop.co.rs/internal/jobs"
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
	var cfg config.Config
	cfg.DB.DSN = dsn
	cfg.DB.MaxIdleTime = "1m"
	cfg.DB.MaxIdleConns = 3
	db, err := database.Open(cfg)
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
	f.request("GET", "/v1/movies?cursor=true&sort=year", "", 422)
	f.request("POST", "/v1/movies", body, 201)
	page := f.request("GET", "/v1/movies?cursor=true&page_size=1", "", 200)
	meta := page["metadata"].(map[string]any)
	if meta["next_after"] == nil || meta["total_records"] != nil {
		t.Fatal("invalid cursor metadata")
	}
	second := f.request("GET", fmt.Sprintf("/v1/movies?cursor=true&after=%.0f", meta["next_after"]), "", 200)
	if len(second["movies"].([]any)) == 0 {
		t.Fatal("empty next page")
	}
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
	defer func() { f.bearer = ""; f.request("POST", "/v1/tokens/refresh", body, 401) }()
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

func TestRoleAndSessionBoundaries(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"dashboard": true}
	f.handler = f.routes()
	f.request("GET", "/v1/admin/overview", "", 401)
	adminID := f.register("admin@example.org")
	userID := f.register("user@example.org")
	if err := f.models.Permissions.AddForUser(t.Context(), adminID, "users:manage"); err != nil {
		t.Fatal(err)
	}
	other := f.login("user@example.org")
	f.request("GET", "/v1/admin/overview", "", 403)
	f.request("PUT", "/v1/admin/console/plans", "{}", 403)
	otherToken := f.bearer
	f.bearer = ""
	f.login("admin@example.org")
	f.request("GET", "/v1/admin/overview", "", 200)
	f.request("PUT", "/v1/admin/console/plans", "{}", 422)
	f.request("PUT", "/v1/admin/console/plans", `{"limits":{"name":"free","organizations":3,"resources":100,"members":5,"storage_bytes":104857600}}`, 200)
	for _, section := range []string{"recurring", "churn", "refunds", "webhooks", "sessions", "keys", "permissions", "errors", "queue", "users", "organizations", "audit", "roles", "plans", "subscriptions", "revenue", "features", "performance"} {
		f.request("GET", "/v1/admin/console/"+section, "", 200)
	}
	f.request("DELETE", fmt.Sprintf("/v1/me/sessions/%.0f", other["session_id"]), "", 404)
	f.request("GET", "/v1/admin/users?after=-1", "", 422)
	f.request("PUT", fmt.Sprintf("/v1/admin/users/%d/role", adminID), `{"role":"reader"}`, 403)
	path := fmt.Sprintf("/v1/admin/users/%d/role", userID)
	f.request("PUT", path, `{"role":"bogus"}`, 422)
	f.request("PUT", path, `{"role":"editor"}`, 200)
	f.request("DELETE", "/v1/me/sessions", "", 200)
	f.request("GET", "/v1/me", "", 401)
	f.bearer = otherToken
	f.request("GET", "/v1/me", "", 401)
	f.bearer = ""
	f.login("user@example.org")
	f.request("POST", "/v1/movies", `{}`, 422)
	f.request("DELETE", "/v1/me", `{"current_password":"test-password"}`, 200)
	f.request("GET", "/v1/me", "", 401)
}

func TestPasswordChange(t *testing.T) {
	f := setup(t)
	f.register("change@example.org")
	f.login("change@example.org")
	f.request("PUT", "/v1/me/password", `{"current_password":"test-password","new_password":"changed-password"}`, 200)
	f.request("GET", "/v1/me", "", 401)
	f.bearer = ""
	f.request("POST", "/v1/tokens/authentication", `{"email":"change@example.org","password":"test-password"}`, 401)
	for range 5 {
		f.request("POST", "/v1/tokens/authentication", `{"email":"change@example.org","password":"wrong-pass"}`, 401)
	}
	pair := f.request("POST", "/v1/tokens/authentication", `{"email":"change@example.org","password":"changed-password"}`, 201)
	f.bearer = pair["authentication_token"].(map[string]any)["token"].(string)
	kinds := map[string]int{}
	for _, entry := range f.request("GET", "/v1/me/security", "", 200)["events"].([]any) {
		kinds[entry.(map[string]any)["event"].(string)]++
	}
	if kinds["password_changed"] != 1 || kinds["failed_signins"] != 1 {
		t.Fatal("security events", kinds)
	}
}

type stopOnSend struct{ cancel context.CancelFunc }

func (s stopOnSend) Send(string, string, any) error { s.cancel(); return nil }

type unavailableMail struct{}

func (unavailableMail) Send(string, string, any) error { return io.ErrClosedPipe }

func TestDeliveryLease(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	var id int64
	if err := f.models.DB.QueryRowContext(ctx, `INSERT INTO users(name,email,password_hash,activated) VALUES('Fixture','queue@example.org','fixture',false) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := jobs.Enqueue(ctx, f.models.DB, "queue@example.org", data.ScopeActivation); err != nil {
			t.Fatal(err)
		}
	}
	worker := jobs.Worker{Models: f.models, Sender: unavailableMail{}, Logger: f.logger}
	if ok, err := worker.Deliver(ctx); !ok || err != io.ErrClosedPipe {
		t.Fatalf("expected delivery failure, got %v", err)
	}
	if ok, err := worker.Deliver(ctx); ok || err != nil {
		t.Fatalf("lease ignored: %v", err)
	}
	if _, err := f.models.DB.ExecContext(ctx, "UPDATE mail_jobs SET due=now() WHERE user_id=$1", id); err != nil {
		t.Fatal(err)
	}
	f.delivered(t, "activationToken")
	if err := jobs.Enqueue(ctx, f.models.DB, "queue@example.org", data.ScopeActivation); err != nil {
		t.Fatal(err)
	}
	delivery, cancel := context.WithCancel(ctx)
	defer cancel()
	worker.Sender = stopOnSend{cancel}
	if found, e := worker.Deliver(delivery); !found || e != nil || delivery.Err() == nil {
		t.Fatal("lost acknowledgement on shutdown", e)
	}
	if ok, err := worker.Deliver(ctx); ok || err != nil {
		t.Fatal("duplicate delivery")
	}
	if err := jobs.Enqueue(ctx, f.models.DB, "queue@example.org", data.ScopeActivation); err != nil {
		t.Fatal(err)
	}
	if _, err := f.models.DB.ExecContext(ctx, "UPDATE users SET activated=true,version=version+1 WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if ok, err := worker.Deliver(ctx); !ok || err != nil {
		t.Fatal("superseded request was not discarded")
	}
}

func TestConcurrentRefresh(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	var id int64
	if err := f.models.DB.QueryRowContext(ctx, `INSERT INTO users(name,email,password_hash,activated) VALUES('Fixture','rotate@example.org','fixture',true) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	u, err := f.models.Users.GetByEmail(ctx, "rotate@example.org")
	if err != nil {
		t.Fatal(err)
	}
	svc := f.authService()
	first, err := svc.Login(ctx, u, "")
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := svc.Rotate(ctx, first.Refresh.Plaintext); results <- err }()
	}
	successes := 0
	for range 2 {
		if err := <-results; err == nil {
			successes++
		} else if !errors.Is(err, data.ErrRecordNotFound) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful rotations = %d", successes)
	}
	sessions, err := f.models.Tokens.Sessions(ctx, id)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("remaining sessions: %d, error: %v", len(sessions), err)
	}
}

func TestIdempotentCreate(t *testing.T) {
	f := setup(t)
	id := f.register("repeat@example.org")
	movie := func() *data.Movie { return &data.Movie{Title: "Repeat", Year: 2024, Genres: []string{"test"}} }
	first, second := movie(), movie()
	ctx := t.Context()
	if err := f.models.CreateMovie(ctx, id, "key", first); err != nil {
		t.Fatal(err)
	}
	if err := f.models.CreateMovie(ctx, id, "key", second); err != nil || first.ID != second.ID {
		t.Fatal("duplicate movie")
	}
	different := movie()
	different.Title = "Other"
	if err := f.models.CreateMovie(ctx, id, "key", different); !errors.Is(err, data.ErrEditConflict) {
		t.Fatal("payload mismatch")
	}
	if err := f.models.Movies.Update(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := f.models.Movies.Update(ctx, second); !errors.Is(err, data.ErrEditConflict) {
		t.Fatal("lost update")
	}
	if err := f.models.Movies.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
}
func TestReadinessOnClosedPool(t *testing.T) {
	f := setup(t)
	_ = f.models.DB.Close()
	f.request("GET", "/v1/files/missing", "", 500)
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func TestOrganizations(t *testing.T) {
	f := setup(t)
	f.register("owner@example.org")
	memberID := f.register("member@example.org")
	f.login("owner@example.org")
	owner := f.bearer
	job := f.request("POST", "/v1/me/exports", "", 202)
	if _, err := f.models.DB.ExecContext(t.Context(), "UPDATE exports SET expires=now() WHERE id=$1", job["id"]); err != nil {
		t.Fatal(err)
	}
	retry := f.request("POST", "/v1/me/exports", "", 202)
	if job["id"] == retry["id"] {
		t.Fatal("expired export reused")
	}
	job = retry
	exportPath := fmt.Sprintf("/v1/me/exports/%.0f?part=1", job["id"])
	if err := f.models.BuildExport(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.request("GET", exportPath, "", 200)
	f.request("PUT", "/v1/me/settings", `{"locale":"sr"}`, 200)
	f.request("GET", "/v1/me/export", "", 200)
	f.request("PUT", "/v1/me/notifications", `{"email":true}`, 200)
	f.request("GET", "/v1/me/notifications", "", 200)
	file := f.request("POST", "/v1/files", "%PDF-1.7", 201)
	org := f.request("POST", "/v1/organizations", `{"name":"Example"}`, 201)
	path := fmt.Sprintf("/v1/organizations/%.0f", org["id"])
	f.request("POST", path+"/resources", `{"payload":{"example":true}}`, 201)
	f.request("GET", path+"/resources?before=-1", "", 422)
	f.request("DELETE", path+"/members/999999", "", 404)
	if _, err := f.models.DB.ExecContext(t.Context(), `INSERT INTO resources(org_id,payload) SELECT $1,'{}' FROM generate_series(1,100)`, org["id"]); err != nil {
		t.Fatal(err)
	}
	page := f.request("GET", path+"/resources", "", 200)
	last := f.request("GET", fmt.Sprintf("%s/resources?before=%.0f", path, page["next_before"]), "", 200)
	if len(last["data"].([]any)) != 1 || last["next_before"] != nil {
		t.Fatal("invalid resource cursor")
	}
	f.request("POST", path+"/invitations", `{"email":"member@example.org","role":"reader"}`, 200)
	f.bearer = ""
	f.login("member@example.org")
	memberToken := f.bearer
	f.request("GET", exportPath, "", 404)
	f.request("GET", path+"/resources", "", 404)
	f.request("POST", path+"/accept", "", 200)
	f.request("GET", path+"/members", "", 200)
	f.request("GET", path+"/audit", "", 403)
	f.request("GET", path+"/resources", "", 200)
	f.request("POST", path+"/resources", `{"payload":{}}`, 403)
	f.request("GET", "/v1/files/"+file["id"].(string), "", 404)
	f.request("DELETE", path, "", 403)
	f.bearer = owner
	f.request("GET", path+"/audit", "", 200)
	f.request("POST", path+"/invitations", `{"email":"pending@example.org","role":"reader"}`, 200)
	invite := f.request("GET", path+"/invitations", "", 200)["data"].([]any)[0].(map[string]any)
	invitePath := fmt.Sprintf("%s/invitations/%.0f", path, invite["id"])
	f.request("DELETE", invitePath, "", 200)
	f.request("DELETE", invitePath, "", 404)
	f.request("PUT", path+"/roles", `{"name":"producer","can_write":true}`, 200)
	f.request("PUT", fmt.Sprintf("%s/members/%d", path, memberID), `{"role":"producer"}`, 200)
	f.request("DELETE", "/v1/me", `{"current_password":"test-password"}`, 409)
	f.bearer = memberToken
	f.request("POST", path+"/resources", `{"payload":{}}`, 201)
	f.request("GET", "/v1/organizations?before=0", "", 422)
	if len(f.request("GET", fmt.Sprintf("/v1/organizations?before=%.0f", org["id"]), "", 200)["organizations"].([]any)) != 0 {
		t.Fatal("organization cursor repeated")
	}
	f.bearer = owner
	f.request("PUT", path+"/transfer", fmt.Sprintf(`{"user_id":%d}`, memberID), 200)
	f.request("DELETE", path, "", 403)
	f.bearer = memberToken
	f.request("DELETE", path, "", 200)
	f.request("GET", path, "", 404)
}

func TestQueuedEmail(t *testing.T) {
	f := setup(t)
	f.register("changequeue@example.org")
	f.login("changequeue@example.org")
	f.request("POST", "/v1/me/email", `{"password":"test-password","email":"newmail@example.org"}`, 200)
	if len(f.inbox) > 0 {
		t.Fatal("sent before worker")
	}
	code := f.delivered(t, "Token")
	f.request("PUT", "/v1/me/email", fmt.Sprintf(`{"password":"test-password","token":%q}`, code), 200)
	f.request("GET", "/v1/me", "", 401)
	f.bearer = ""
	f.login("newmail@example.org")
}

func TestAPIKeys(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"api-keys": true}
	f.handler = f.routes()
	f.request("GET", "/v1/me/keys", "", 401)
	f.register("readerkey@example.org")
	f.login("readerkey@example.org")
	k := f.request("POST", "/v1/me/keys?scope=list", "", 201)["api_key"].(map[string]any)
	if f.request("GET", "/v1/me/keys", "", 200)["api_keys"].([]any)[0].(map[string]any)["key"] != nil {
		t.Fatal("exposed key")
	}
	check := func(method, path string, want int) {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("X-API-Key", k["key"].(string))
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(path, w.Code)
		}
	}
	check("GET", "/v1/movies", 200)
	check("GET", "/v1/movies/1", 401)
	next := f.request("PUT", fmt.Sprintf("/v1/me/keys/%.0f", k["id"]), "", 200)["api_key"].(map[string]any)
	check("GET", "/v1/movies", 401)
	k = next
	check("GET", "/v1/movies", 200)
	check("GET", "/v1/movies/1", 401)
	check("POST", "/v1/movies", 401)
	check("GET", "/v1/me", 401)
	f.request("DELETE", fmt.Sprintf("/v1/me/keys/%.0f", k["id"]), "", 200)
	check("GET", "/v1/movies", 401)
}

func TestDeliveryRetry(t *testing.T) {
	f := setup(t)
	id := f.register("delivery@example.org")
	f.login("delivery@example.org")
	device := f.request("POST", "/v1/me/devices", `{"label":"Browser","password":"test-password"}`, 200)["devices"].(map[string]any)
	f.request("GET", "/v1/me/devices", "", 200)
	f.request("DELETE", fmt.Sprintf("/v1/me/devices/%.0f", device["id"]), "", 200)
	ctx := t.Context()
	var job int64
	err := f.models.DB.QueryRowContext(ctx, `UPDATE deliveries SET attempts=4,due='epoch' WHERE channel='email' AND notice_id IN (SELECT id FROM notices WHERE user_id=$1) RETURNING id`, id).Scan(&job)
	if err != nil {
		t.Fatal(err)
	}
	worker := jobs.Worker{Models: f.models, Sender: unavailableMail{}, Logger: f.logger}
	if !worker.DeliverNotice(ctx) {
		t.Fatal("missing delivery")
	}
	path := fmt.Sprintf("/v1/admin/deliveries/%d/retry", job)
	f.request("POST", path, "", 403)
	if err = f.models.Permissions.AddForUser(ctx, id, "users:manage"); err != nil {
		t.Fatal(err)
	}
	f.request("POST", path, "", 200)
	f.request("POST", path, "", 404)
	var reset bool
	if err = f.models.DB.QueryRowContext(ctx, "SELECT attempts=0 AND last_error IS NULL AND failed_at IS NULL FROM deliveries WHERE id=$1", job).Scan(&reset); err != nil || !reset {
		t.Fatal("delivery was not reset")
	}
}

func TestMaintenanceWindow(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	email := "maintenance@example.org"
	f.register(email)
	u, err := f.models.Users.GetByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, old, err := f.models.ReserveCheckout(ctx, u, "rejected", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.models.ReleaseRejected(ctx, ref, old); err != nil {
		t.Fatal(err)
	}
	_, _, current, err := f.models.ReserveCheckout(ctx, u, "expired", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.models.DB.ExecContext(ctx, "UPDATE checkout_scopes SET retired_at=retired_at-interval '91 days' WHERE attempt=$1", old); err != nil {
		t.Fatal(err)
	}
	if _, err = f.models.DB.ExecContext(ctx, "UPDATE billing_accounts SET reserved_until=now()-interval '1 hour' WHERE reference=$1", ref); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var preserved bool
		if e := f.models.DB.QueryRow("SELECT b.attempt IS NULL AND c.attempt=$2 FROM billing_accounts b JOIN checkout_scopes c USING(reference) WHERE b.reference=$1 ORDER BY c.created_at LIMIT 1", ref, current).Scan(&preserved); e != nil || !preserved {
			t.Error("retention", e)
		}
	})
	if _, err := f.models.DB.ExecContext(t.Context(), "INSERT INTO org_events(action,created_at) VALUES('expired',now()-interval '3 days'),('recent',now())"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if got, err := f.models.Cleanup(t.Context(), 1); err != nil || got != want {
			t.Fatalf("cleanup claimed=%v err=%v", got, err)
		}
	}
	var n int
	if err := f.models.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM org_events WHERE action IN ('recent','expired')").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestMovieCacheRevision(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	before, err := f.models.Movies.Revision(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.models.DB.ExecContext(ctx, "UPDATE movies SET title=title WHERE false"); err != nil {
		t.Fatal(err)
	}
	after, err := f.models.Movies.Revision(ctx)
	if err != nil || after == before {
		t.Fatal("revision unchanged", err)
	}
}

func TestConsentHistory(t *testing.T) {
	f := setup(t)
	const path = "/v1/me/consents"
	f.request("GET", path, "", 401)
	f.register("consent@example.org")
	f.login("consent@example.org")
	f.request("POST", path, `{"purpose":"marketing","policy_version":"1"}`, 422)
	for _, v := range []bool{true, false} {
		f.request("POST", path, fmt.Sprintf(`{"purpose":"marketing","policy_version":"1","granted":%t}`, v), 200)
	}
	events := f.request("GET", path, "", 200)["consents"].([]any)
	if len(events) != 2 || events[0].(map[string]any)["granted"] != false {
		t.Fatal("missing withdrawal")
	}
	f.bearer = ""
	f.register("private@example.org")
	f.login("private@example.org")
	if len(f.request("GET", path, "", 200)["consents"].([]any)) != 0 {
		t.Fatal("foreign records")
	}
}

func TestStagingRequiresStorage(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "")
	f := setup(t)
	for _, method := range []string{"POST", "PUT"} {
		f.request(method, "/v1/me/uploads", "{}", 401)
	}
	f.register("upload@example.org")
	f.login("upload@example.org")
	for _, method := range []string{"POST", "PUT"} {
		f.request(method, "/v1/me/uploads", "{}", 404)
	}
}

func TestConsoleMutations(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"dashboard": true, "api-keys": true, "billing": true, "quotas": true}
	f.handler = f.routes()
	admin := f.register("operator@example.org")
	if e := f.models.Permissions.AddForUser(ctx, admin, "users:manage"); e != nil {
		t.Fatal(e)
	}
	id := f.register("subject@example.org")
	login := f.login("subject@example.org")
	key := f.request("POST", "/v1/me/keys", "", 201)["api_key"].(map[string]any)
	f.request("PUT", "/v1/me/notifications", `{"webhook":true}`, 422)
	t.Setenv("GO_API_USER_WEBHOOKS", fmt.Sprintf(`{"%d":{"url":"https://example.org","secret":"01234567890123456789012345678901"}}`, id))
	f.request("PUT", "/v1/me/notifications", `{"email":true,"webhook":true}`, 200)
	f.request("PUT", "/v1/me/notifications", `{"email":true,"webhook":false}`, 200)
	org := f.request("POST", "/v1/organizations", `{"name":"Original"}`, 201)
	f.bearer = ""
	f.login("operator@example.org")
	const console = "/v1/admin/console/"
	for _, item := range []struct {
		name string
		id   any
	}{{"keys", key["id"]}, {"sessions", login["session_id"]}} {
		for _, tc := range []struct {
			owner  int64
			status int
		}{{admin, 404}, {id, 200}, {id, 404}} {
			f.request("PUT", console+item.name, fmt.Sprintf(`{"owner":%d,"id":%.0f}`, tc.owner, item.id), tc.status)
		}
	}
	f.request("PUT", console+"feature", `{"name":"dashboard","enabled":false}`, 422)
	for _, enable := range []bool{false, true} {
		f.request("PUT", console+"feature", fmt.Sprintf(`{"name":"quotas","enabled":%t}`, enable), 200)
		if f.request("GET", console+"features", "", 200)["features"].(map[string]any)["quotas"] != enable {
			t.Fatal("switch not applied")
		}
	}
	f.request("PUT", console+"organization", `{}`, 422)
	f.request("PUT", console+"organization", fmt.Sprintf(`{"name":"Revised","id":%.0f}`, org["id"]), 200)
	f.request("PUT", console+"activate", fmt.Sprintf(`{"id":%d}`, admin), 403)
	f.request("PUT", console+"activate", fmt.Sprintf(`{"id":%d}`, id), 404)
	f.request("PUT", console+"refunds", "{}", 422)
	f.request("PUT", console+"webhooks", `{"id":9999999}`, 404)
	f.request("GET", console+"endpoints", "", 200)
	f.request("GET", console+"unknown", "", 404)
	f.request("GET", console+"users?after=-1", "", 422)
	f.configuration.Environment = "production"
	f.request("GET", console+"users", "", 403)
}

func TestManagedKeyRotation(t *testing.T) {
	f := setup(t)
	f.register("managed@example.org")
	ctx := t.Context()
	u, e := f.models.Users.GetByEmail(ctx, "managed@example.org")
	if e != nil {
		t.Fatal(e)
	}
	k, e := f.models.IssueKey(ctx, u, "list")
	if e != nil {
		t.Fatal(e)
	}
	next := "cg_" + rand.Text()
	if ok, e := f.models.RotateManagedKey(ctx, k.Secret, next); ok || e != nil {
		t.Fatal("early rotation", e)
	}
	if _, e = f.models.DB.ExecContext(ctx, "UPDATE api_keys SET expires=now()+interval '1 day' WHERE id=$1", k.ID); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if ok, e := f.models.RotateManagedKey(ctx, k.Secret, next); !ok || e != nil {
			t.Fatal("rotation", e)
		}
	}
	if _, e := f.models.MovieReader(ctx, k.Secret, "list"); e != data.ErrRecordNotFound {
		t.Fatal("old key still valid")
	}
	if _, e := f.models.MovieReader(ctx, next, "list"); e != nil {
		t.Fatal(e)
	}
}
