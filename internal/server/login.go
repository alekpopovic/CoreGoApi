package server

import (
	"crypto/rand"
	_ "embed"
	"io"
	"net/http"
	"os"
	"strings"
)

//go:embed login.html
var localLogin string

func (a *application) loginPage(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("OIDC_REDIRECT_URL") != "http://localhost:4000/auth/callback" || os.Getenv("OIDC_ISSUER") != "http://id.localhost:8180/realms/corego" {
		a.notFoundResponse(w, r)
		return
	}
	nonce := rand.Text()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	_, _ = io.WriteString(w, strings.ReplaceAll(localLogin, "NONCE", nonce))
}
