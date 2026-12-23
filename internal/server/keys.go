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
		key, err := a.models.IssueKey(r.Context(), u)
		a.respond(w, r, 201, envelope{"api_key": key}, err)
	case "GET":
		keys, err := a.models.Keys(r.Context(), u)
		a.respond(w, r, 200, envelope{"api_keys": keys}, err)
	case "DELETE":
		id, err := a.readIDParam(r)
		if err != nil {
			a.notFoundResponse(w, r)
			return
		}
		a.respond(w, r, 200, envelope{"message": "revoked"}, a.models.RevokeKey(r.Context(), u.ID, id))
	}
}
