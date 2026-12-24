package server

import (
	"api.codepop.co.rs/internal/cache"
	"api.codepop.co.rs/internal/data"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestConsoleInputContracts(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"api-keys": true, "dashboard": true, "billing": true}
	f.handler = f.routes()
	const email = "inputs@example.invalid"
	id := f.register(email)
	f.request("POST", "/v1/users", `{"name":"Test","email":"inputs@example.invalid","password":"test-password"}`, 422)
	f.login(email)
	if e := f.models.Permissions.AddForUser(ctx, id, "users:manage"); e != nil {
		t.Fatal(e)
	}
	for _, item := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "admin/users?after=1", "", 200},
		{"PUT", "admin/users/not-an-id/role", "{}", 404},
		{"POST", "admin/jobs/not-an-id/retry", "", 404},
		{"POST", "admin/jobs/90000000/retry", "", 404},
		{"POST", "admin/deliveries/bad/retry", "", 404},
		{"GET", "admin/console/monthly?after=-1", "", 422},
		{"PUT", "admin/console/bulk", "{", 400},
		{"PUT", "admin/console/activate", "{}", 403},
		{"PUT", "admin/console/organization", "{}", 422},
		{"PUT", "admin/console/feature", "{}", 422},
		{"PUT", "admin/console/plans", "{}", 422},
		{"PUT", "admin/console/keys", "{}", 400},
		{"PUT", "admin/console/sessions", `{"id":9999999,"owner":9999999}`, 404},
		{"PUT", "admin/console/coupons", "{}", 422},
		{"PUT", "admin/console/refunds", "{}", 422},
		{"PUT", "admin/console/refunds", `{"payment":"txn_missing","reason":"fixture","amount":-1}`, 422},
		{"PUT", "admin/console/refunds", `{"payment":"txn_missing","reason":"fixture"}`, 409},
		{"PUT", "admin/console/webhooks", "{}", 404},
		{"GET", "me/consents?before=bad", "", 422},
		{"GET", "me/consents?before=1", "", 200},
		{"POST", "me/consents", "{", 400},
		{"POST", "me/devices", "{", 400},
		{"POST", "me/devices", `{"password":"test-password","label":" "}`, 422},
		{"DELETE", "me/devices/bad", "", 404},
		{"PUT", "me/notifications", "{", 400},
		{"GET", "me/notifications?before=1", "", 200},
		{"PUT", "me/notifications", `{"push":{"endpoint":"http://example.invalid/"}}`, 422},
		{"PUT", "me/notifications", `{"push":{"endpoint":"https://fcm.googleapis.com/test"}}`, 200},
		{"POST", "me/keys?scope=other", "", 422},
		{"PUT", "me/keys/bad", "", 404},
		{"DELETE", "me/keys/bad", "", 404},
		{"DELETE", "me/sessions/bad", "", 404},
		{"POST", "tokens/refresh", "{", 400},
		{"PUT", "me/subscription/auto-seats", "{", 400},
		{"PUT", "me/subscription/auto-seats", "{}", 422},
		{"POST", "me/checkout", `{"effective_at":"2030-01-01T00:00:00Z"}`, 422},
		{"POST", "me/subscription/preview", `{"plan":"monthly"}`, 404},
		{"POST", "me/subscription/uncancel", "", 404},
		{"DELETE", "me/subscription", "", 404},
		{"GET", "me/payments/invalid", "", 404},
		{"POST", "me/portal", "", 404},
	} {
		f.request(item.method, "/v1/"+item.path, item.body, item.status)
	}
	f.configuration.Features = map[string]bool{"dashboard": true}
	for _, section := range []string{"review", "refunds", "coupons"} {
		f.request("PUT", "/v1/admin/console/"+section, "{}", 404)
	}
}

func TestInvalidAccountRequests(t *testing.T) {
	f := setup(t)
	t.Setenv("OIDC_ISSUER", "")
	f.request("POST", "/v1/tokens/oidc", "{}", 404)
	for _, action := range []string{"authentication", "activation", "password-reset"} {
		f.request("POST", "/v1/tokens/"+action, "{", 400)
	}
	for _, action := range []string{"password", "activated"} {
		f.request("PUT", "/v1/users/"+action, "{", 400)
	}
	f.request("PUT", "/v1/users/password", fmt.Sprintf(`{"token":%q,"password":"fresh-test-password"}`, strings.Repeat("f", 26)), 422)
	const email = "nonexistent-account@example.invalid"
	body := fmt.Sprintf(`{"email":%q,"password":"fixture-password"}`, email)
	for range 10 {
		f.request("POST", "/v1/tokens/authentication", body, 401)
	}
	f.request("POST", "/v1/tokens/authentication", body, 429)
}

func TestScopedRequestLimits(t *testing.T) {
	f := setup(t)
	org := newReviewOrg(t, "limittest", 3)
	path := org.path + "/members"
	f.configuration.Limiter.Enabled = true
	f.configuration.Limiter.Burst = 20
	f.configuration.Limiter.RPS = 10
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	remote := rand.Text() + ".invalid"
	check := func(h http.Handler, method, path string, u *data.User, expected int) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = remote
		h.ServeHTTP(w, f.contextSetUser(r, u))
		if w.Code != expected {
			t.Fatalf("%s %d want %d", path, w.Code, expected)
		}
	}
	check(f.identityLimits(next), "GET", path, org.u, 204)
	check(f.requireActivatedUser(next), "GET", "/v1/me", &data.User{ID: 1}, 403)
	check(f.recoverPanic(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("fixture") })), "GET", "/probe", org.u, 500)
	url := os.Getenv("TEST_REDIS_URL")
	if url != "" {
		store, err := cache.Open(url)
		if err != nil {
			t.Fatal(err)
		}
		f.cache = store
		// Independent local limiters must agree on the shared account budget.
		for range 6 {
			check(f.rateLimit(next), "POST", "/v1/tokens/authentication", org.u, 204)
		}
		check(f.rateLimit(next), "POST", "/v1/tokens/authentication", org.u, 429)
		check(f.identityLimits(next), "GET", path, org.u, 204)
		_ = store.Close()
		check(f.identityLimits(next), "GET", path, org.u, 503)
	}
	if err := f.models.DB.Close(); err != nil {
		t.Fatal(err)
	}
	f.cache = nil
	check(f.identityLimits(next), "GET", path, org.u, 500)
}
