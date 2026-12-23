package server

import (
	"fmt"
	"testing"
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
