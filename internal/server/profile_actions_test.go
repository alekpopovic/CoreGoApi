package server

import (
	"fmt"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProfileEmailAndMFA(t *testing.T) {
	f := setup(t)
	const email = "profile-actions@example.org"
	const dest = "updated-profile@example.org"
	const mail = "/v1/me/email"
	const mfa = "/v1/me/mfa"
	const confirm = `{"current_password":"test-password"}`
	f.register(email)
	f.login(email)
	f.request("PATCH", "/v1/me", "{", 400)
	f.request("PATCH", "/v1/me", `{"name":" "}`, 422)
	f.request("PATCH", "/v1/me", `{"name":"Test Profile"}`, 200)
	f.request("PUT", "/v1/me/password", "{", 400)
	f.request("PUT", "/v1/me/password", fmt.Sprintf(`{"current_password":%q}`, strings.Repeat("x", 73)), 401)
	f.request("PUT", "/v1/me/password", "{}", 401)
	f.request("PUT", "/v1/me/password", confirm, 422)
	f.request("POST", mail, "{", 400)
	f.request("POST", mail, "{}", 401)
	f.request("POST", mail, `{"password":"test-password","email":"invalid"}`, 422)
	f.request("POST", mail, fmt.Sprintf(`{"password":"test-password","email":%q}`, dest), 200)
	code := f.delivered(t, "Token")
	f.request("PUT", mail, `{"password":"test-password","token":"bad"}`, 404)
	f.request("PUT", mail, fmt.Sprintf(`{"password":"test-password","token":%q}`, code), 200)
	f.request("GET", "/v1/me/security", "", 401)
	f.bearer = ""
	f.login(dest)
	f.request("POST", mfa, confirm, 503)
	f.configuration.MFAKey = make([]byte, 32)
	key, e := otp.NewKeyFromURL(f.request("POST", mfa, confirm, 201)["uri"].(string))
	if e != nil {
		t.Fatal("enrollment failed")
	}
	f.request("PUT", mfa, confirm, 401)
	if time.Now().Unix()%30 >= 27 {
		time.Sleep(3 * time.Second)
	}
	pin, e := totp.GenerateCode(key.Secret(), time.Now())
	if e != nil {
		t.Fatal("code generation failed")
	}
	reply := f.request("PUT", mfa, fmt.Sprintf(`{"current_password":"test-password","code":%q}`, pin), 200)
	if len(reply["recovery_codes"].([]any)) != 8 {
		t.Fatal("recovery codes missing")
	}
	f.bearer = ""
	f.request("POST", "/v1/tokens/authentication", fmt.Sprintf(`{"email":%q,"password":"test-password"}`, dest), 401)
	f.verifyMFAChallenges(dest, reply["recovery_codes"].([]any))
	// Leave no enrolled user behind for the guarded migration rollback.
	user, err := f.models.Users.GetByEmail(t.Context(), dest)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.models.DeleteAccount(t.Context(), user); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) verifyMFAChallenges(email string, codes []any) {
	f.Helper()
	f.configuration.Features = map[string]bool{"dashboard": true, "billing": true, "api-keys": true}
	f.configuration.RPID = "localhost"
	f.configuration.RPOrigin = "http://localhost:4000"
	f.configuration.Origins = []string{"https://app.example.org"}
	f.handler = f.routes()
	u, err := f.models.Users.GetByEmail(f.Context(), email)
	if err != nil {
		f.Fatal(err)
	}
	if err = f.models.Permissions.AddForUser(f.Context(), u.ID, "users:manage"); err != nil {
		f.Fatal(err)
	}
	result := f.request("POST", "/v1/tokens/authentication", fmt.Sprintf(`{"email":%q,"password":"test-password","code":%q}`, email, codes[0]), 201)
	f.bearer = result["authentication_token"].(map[string]any)["token"].(string)
	send := func(method, path, body, code string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/v1/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+f.bearer)
		r.Header.Set("Origin", f.configuration.Origins[0])
		r.Header.Set("X-MFA-Code", code)
		f.handler.ServeHTTP(w, r)
		return w
	}
	for _, item := range []struct{ method, path, body string }{
		{"PUT", "admin/users/9999999/status", `{"state":"deleted"}`},
		{"PUT", "admin/console/review", `{"name":"refund:txn_test"}`},
		{"PUT", "admin/console/bulk", `{"action":"lock","ids":[9999999]}`},
		{"PUT", "admin/console/refunds", `{"payment":"txn_test","reason":"duplicate"}`},
		{"PUT", "admin/console/coupons", `{"enabled":true}`},
		{"DELETE", "organizations/9999999", ""},
		{"POST", "me/keys", ""},
		{"POST", "me/email", `{"password":"test-password","email":"other@example.invalid"}`},
		{"POST", "me/passkeys", `{"password":"test-password"}`},
		{"DELETE", "me/passkeys/1", ""},
		{"DELETE", "me/subscription/schedule", ""},
		{"POST", "me/subscription/pause", ""},
		{"PUT", "me/subscription", `{"plan":"monthly","effective_at":"2030-01-01T00:00:00Z"}`},
		{"DELETE", "me", `{"current_password":"test-password"}`},
	} {
		w := send(item.method, item.path, item.body, "")
		if w.Code != 401 || w.Header().Get("X-MFA-Required") != "true" {
			f.Errorf("%s %s expected a fresh factor challenge, got %d", item.method, item.path, w.Code)
		}
		for _, name := range []string{"X-MFA-Required", "Retry-After"} {
			if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), name) {
				f.Errorf("browser cannot read %s", name)
			}
		}
	}
	// Recovery codes used at login or for a prior action cannot authorize a second action.
	for i, code := range []string{codes[0].(string), codes[1].(string), codes[1].(string)} {
		if got := send("POST", "me/keys", "", code).Code; got != []int{401, 201, 401}[i] {
			f.Errorf("attempt %d got %d", i, got)
		}
	}
}

func TestOrganizationQuotaBoundaries(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.configuration.Features = map[string]bool{"quotas": true, "billing": true}
	f.handler = f.routes()
	const email = "quota-boundary@example.org"
	owner := f.register(email)
	f.login(email)
	const base = "/v1/organizations"
	f.request("POST", base, "{", 400)
	f.request("POST", base, "{}", 409)
	plan, e := f.models.Limits(ctx, owner, 0)
	if e != nil {
		t.Fatal(e)
	}
	initial := plan
	defer func() {
		if e := f.models.UpdateLimits(ctx, initial); e != nil {
			t.Error(e)
		}
	}()
	plan.Organizations = 1
	plan.Resources = 1
	plan.Bytes = 2
	if e = f.models.UpdateLimits(ctx, plan); e != nil {
		t.Fatal(e)
	}
	id := int64(f.request("POST", base, `{"name":"Boundaries"}`, 201)["id"].(float64))
	path := fmt.Sprintf("%s/%d", base, id)
	f.request("POST", base, `{"name":"Blocked"}`, 409)
	f.request("PUT", path+"/settings", "{}", 409)
	f.request("PUT", path+"/settings", `{"settings":{"locale":"sr"}}`, 200)
	if f.request("GET", path, "", 200)["data"].(map[string]any)["role"] != "owner" {
		t.Fatal("role missing")
	}
	f.request("POST", path+"/invitations", `{"role":"invalid"}`, 409)
	f.request("POST", path+"/resources", `{"payload":{}}`, 201)
	f.request("POST", path+"/resources", `{"payload":{}}`, 409)
	f.request("POST", "/v1/files", "%PDF-1.5", 409)
	f.request("GET", fmt.Sprintf("/v1/me/usage?organization=%d", id), "", 200)
	f.request("GET", "/v1/me/usage?organization=0", "", 422)
	f.request("GET", "/v1/me/subscription?organization=invalid", "", 422)
	f.request("GET", "/v1/me/subscription?organization=899999999", "", 404)
	f.request("GET", "/v1/me/subscription/history?organization=899999999", "", 404)
	f.request("POST", "/v1/me/subscription/preview", "{}", 422)
	f.request("PUT", "/v1/me/subscription", `{"plan":"monthly","coupon":"BAD"}`, 422)
	f.request("POST", "/v1/me/checkout", `{"plan":"monthly","seats":0}`, 422)
	f.request("POST", "/v1/me/checkout", "{", 400)
	f.request("GET", "/v1/me/payments", "", 200)
}
