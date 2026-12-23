package server

import (
	"crypto/rand"
	"net/http"
	"strings"
)

const trustedCookie = "__Host-corego-device"

func (a *application) devices(w http.ResponseWriter, r *http.Request) {
	u := a.contextGetUser(r)
	var id int64
	var in struct{ Label, Password string }
	var secret string
	switch r.Method {
	case "POST":
		if err := a.readJSON(w, r, &in); err != nil {
			a.badRequestResponse(w, r, err)
			return
		}
		if ok, e := u.Password.Matches(in.Password); e != nil || !ok || len(in.Password) > 72 {
			a.invalidCredentialsResponse(w, r)
			return
		}
		if strings.TrimSpace(in.Label) == "" || len(in.Label) > 100 {
			a.errorResponse(w, r, 422, "invalid label")
			return
		}
		secret = rand.Text()
	case "DELETE":
		var e error
		id, e = a.readIDParam(r)
		if e != nil {
			a.notFoundResponse(w, r)
			return
		}
	}
	result, err := a.models.Devices(r.Context(), u, id, in.Label, secret)
	if err == nil && secret != "" {
		http.SetCookie(w, &http.Cookie{Name: trustedCookie, Value: secret, Secure: true, HttpOnly: true, Path: "/", SameSite: http.SameSiteStrictMode, MaxAge: 30 * 86400})
	}
	a.respond(w, r, 200, envelope{"devices": result}, err)
}
