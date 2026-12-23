package server

import (
	"net/http"
	"strconv"
)

func (a *application) export(w http.ResponseWriter, r *http.Request) {
	owner := a.contextGetUser(r).ID
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "POST" {
		id, err := a.models.RequestExport(r.Context(), owner)
		a.respond(w, r, 202, envelope{"id": id}, err)
		return
	}
	id, e := a.readIDParam(r)
	if e != nil {
		a.notFoundResponse(w, r)
		return
	}
	part := 0
	if raw := r.URL.Query().Get("part"); raw != "" {
		part, e = strconv.Atoi(raw)
		if e != nil || part < 0 || part > 2147483647 {
			a.errorResponse(w, r, 422, "invalid part")
			return
		}
	}
	out, err := a.models.ExportPart(r.Context(), owner, id, part)
	a.respond(w, r, 200, envelope{"export": out}, err)
}
