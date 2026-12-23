package server

import (
	"crypto/rand"
	_ "embed"
	"io"
	"net/http"
	"strings"
)

//go:embed dashboard.html
var dashboardHTML string

func dashboardPage(w http.ResponseWriter, r *http.Request) {
	nonce := rand.Text()
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, strings.ReplaceAll(dashboardHTML, "NONCE", nonce))
}
func (a *application) dashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	summary, err := a.models.Dashboard(r.Context())
	a.respond(w, r, 200, envelope{"summary": summary}, err)
}
