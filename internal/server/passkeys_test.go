package server

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestPasskeyChallenge(t *testing.T) {
	f := setup(t)
	f.configuration.RPID = "localhost"
	f.configuration.RPOrigin = "http://localhost:4000"
	f.handler = f.routes()
	f.request("POST", "/v1/me/passkeys", "{}", 401)
	id := f.request("POST", "/v1/tokens/passkey", "{}", 200)["ceremony"]
	for range 2 {
		f.request("PUT", "/v1/tokens/passkey", fmt.Sprintf(`{"ceremony":%q,"credential":{}}`, id), 401)
	}
}

func TestBrowserPasskeyLifecycle(t *testing.T) {
	if os.Getenv("COREGO_IDENTITY_TEST") != "1" {
		t.Skip("make coverage-full")
	}
	f := setup(t)
	srv := httptest.NewUnstartedServer(nil)
	origin := "http://" + strings.Replace(srv.Listener.Addr().String(), "127.0.0.1", "localhost", 1)
	f.configuration.Features = map[string]bool{"dashboard": true}
	f.configuration.RPID = "localhost"
	f.configuration.RPOrigin = origin
	f.handler = f.routes()
	srv.Config.Handler = f.handler
	srv.Start()
	defer srv.Close()
	const email = "browser-passkey@example.org"
	f.register(email)
	f.login(email)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "tests/browser/wa.js")
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "TEST_URL="+origin, "FIXTURE="+f.bearer, "PASSKEY_TEST_PASSWORD=test-password")
	if err := cmd.Run(); err != nil {
		t.Fatal("passkey browser test", err)
	}
	const path = "/v1/me/passkeys"
	keys := f.request("GET", path, "", 200)["passkeys"].([]any)
	if len(keys) != 1 {
		t.Fatal("credential missing")
	}
	target := fmt.Sprintf("%s/%.0f", path, keys[0].(map[string]any)["id"])
	f.request("DELETE", target, "", 200)
	f.request("DELETE", target, "", 404)
	f.request("DELETE", path+"/invalid", "", 404)
	f.request("POST", path, "{", 400)
	f.request("POST", path, "{}", 401)
}
