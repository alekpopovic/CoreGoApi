package server

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/oauth2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const localIssuer = "http://id.localhost:8180/realms/corego"
const localCallback = "http://localhost:4000/auth/callback"

func TestOIDCConfiguration(t *testing.T) {
	for _, tt := range []struct {
		env, issuer, redirect string
		ok                    bool
	}{
		{"development", localIssuer, localCallback, true},
		{"production", localIssuer, localCallback, false},
		{"development", localIssuer + ".other", localCallback, false},
		{"development", localIssuer, localCallback + "?other=1", false},
		{"production", "https://login.example.org", "https://example.org/callback", true},
		{"production", "https://bad@example.org", "https://example.org/callback", false},
	} {
		if trustedOIDC(tt.env, tt.issuer, tt.redirect) != tt.ok {
			t.Error(tt.env, tt.issuer)
		}
	}
	t.Setenv("OIDC_ISSUER", localIssuer)
	t.Setenv("OIDC_CLIENT_ID", "corego-api")
	t.Setenv("OIDC_REDIRECT_URL", localCallback)
	t.Setenv("OIDC_SAML_ALIAS", "")
	a := &application{}
	a.configuration.Environment = "development"
	for body, want := range map[string]int{`{"provider":"saml"}`: 422, `{"provider":"external"}`: 422, `{`: 400} {
		w := httptest.NewRecorder()
		a.federated(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != want {
			t.Error(w.Code)
		}
	}
}

func TestLocalIdentity(t *testing.T) {
	if os.Getenv("COREGO_IDENTITY_TEST") != "1" {
		t.Skip("make identity-test")
	}
	t.Setenv("OIDC_ISSUER", localIssuer)
	t.Setenv("OIDC_CLIENT_ID", "corego-api")
	t.Setenv("OIDC_CLIENT_SECRET", "")
	t.Setenv("OIDC_REDIRECT_URL", localCallback)
	t.Setenv("OIDC_SAML_ALIAS", "enterprise")
	f := setup(t)
	f.configuration.Environment = "development"
	transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "id.localhost:8180" {
			return nil, net.ErrClosed
		}
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:8180")
	}}
	defer transport.CloseIdleConnections()
	next := f.routes()
	f.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), oauth2.HTTPClient, &http.Client{Transport: transport})))
	})
	srv := httptest.NewServer(f.handler)
	defer srv.Close()
	const endpoint = "/v1/tokens/oidc"
	root, _ := filepath.Abs("../..")
	for _, realm := range []string{"corego", "enterprise"} {
		email := realm + "@example.org"
		f.bearer = ""
		f.register(email)
		f.login(email)
		f.request("POST", endpoint, "{}", 401)
		// Linking state belongs to the authenticated account and is consumed once.
		linkState := f.request("POST", endpoint, `{"password":"test-password"}`, 200)["state"]
		callback := fmt.Sprintf(`{"state":%q,"code":"invalid"}`, linkState)
		bearer := f.bearer
		f.bearer = ""
		f.request("POST", endpoint, callback, 401)
		f.bearer = bearer
		f.request("POST", endpoint, callback, 401)
		for _, link := range []bool{true, false} {
			input := map[string]string{}
			if link {
				input["password"] = "test-password"
			} else {
				f.bearer = ""
			}
			if realm == "enterprise" {
				input["provider"] = "saml"
			}
			body, _ := json.Marshal(input)
			start := f.request("POST", endpoint, string(body), 200)
			raw := start["url"].(string)
			u, e := url.Parse(raw)
			if e != nil || u.Query().Get("code_challenge_method") != "S256" || (u.Query().Get("kc_idp_hint") == "enterprise") != (realm == "enterprise") {
				t.Fatal("invalid authorization URL")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			cmd := exec.CommandContext(ctx, "node", "tests/browser/identity.js")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "AUTH_URL="+raw, "REALM="+realm)
			response, e := cmd.Output()
			cancel()
			var callback map[string]string
			if e != nil || json.Unmarshal(response, &callback) != nil || callback["state"] != start["state"] {
				t.Fatal("browser redirect failed", realm, link, e)
			}
			result := f.request("POST", endpoint, string(response), 201)
			if !link && result["authentication_token"] == nil {
				t.Fatal("no session")
			}
			f.request("POST", endpoint, string(response), 401)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
		cmd := exec.CommandContext(ctx, "node", "tests/browser/login.js")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "LOCAL_TEST_SERVER="+srv.URL, "REALM="+realm)
		err := cmd.Run()
		cancel()
		if err != nil {
			t.Fatal("login UI failed", realm, err)
		}
	}
}

func TestLocalLoginPage(t *testing.T) {
	t.Setenv("OIDC_ISSUER", localIssuer)
	t.Setenv("OIDC_REDIRECT_URL", localCallback)
	for _, env := range []string{"development", "production"} {
		a := application{}
		a.configuration.Environment = env
		for _, p := range []string{"/auth/login", "/auth/callback?code=never-render"} {
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, httptest.NewRequest("GET", p, nil))
			if env == "development" {
				if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "never-render") || strings.Contains(w.Body.String(), "NONCE") {
					t.Fatal(w.Code)
				}
			} else if w.Code != 404 {
				t.Fatal("login page enabled outside development")
			}
		}
	}
}
