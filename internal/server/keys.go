package server

import (
	"net/http"
	"regexp"
)

var movieReadPath = regexp.MustCompile(`^/v1/movies(/[0-9]+)?$`)

func (a *application) keys(w http.ResponseWriter, r *http.Request) {
	u := a.contextGetUser(r)
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case "POST":
		scope := r.URL.Query().Get("scope")
		if scope == "" {
			scope = "read"
		}
		if scope != "read" && scope != "list" && scope != "details" {
			a.errorResponse(w, r, 422, "invalid scope")
			return
		}
		key, err := a.models.IssueKey(r.Context(), u, scope)
		a.respond(w, r, 201, envelope{"api_key": key}, err)
	case "GET":
		keys, err := a.models.Keys(r.Context(), u)
		a.respond(w, r, 200, envelope{"api_keys": keys}, err)
	case "PUT":
		id, err := a.readIDParam(r)
		if err != nil {
			a.notFoundResponse(w, r)
			return
		}
		key, err := a.models.RotateKey(r.Context(), u, id)
		a.respond(w, r, 200, envelope{"api_key": key}, err)
	case "DELETE":
		id, err := a.readIDParam(r)
		if err != nil {
			a.notFoundResponse(w, r)
			return
		}
		a.respond(w, r, 200, envelope{"message": "revoked"}, a.models.RevokeKey(r.Context(), u.ID, id))
	}
}
