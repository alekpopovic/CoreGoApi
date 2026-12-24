package server

import (
	"api.codepop.co.rs/internal/organizations"

	"encoding/json"
	"errors"
	"github.com/julienschmidt/httprouter"
	"net/http"
	"strconv"
	"strings"
)

func (a *application) organizationRoutes(router *httprouter.Router) {
	for _, route := range []string{"GET /v1/organizations/:id/members", "GET /v1/organizations/:id/audit", "GET /v1/organizations/:id/invitations", "DELETE /v1/organizations/:id/invitations/:invite", "PUT /v1/organizations/:id/transfer", "PUT /v1/organizations/:id/roles", "PUT /v1/organizations/:id/members/:member", "GET /v1/organizations", "POST /v1/organizations", "GET /v1/organizations/:id", "DELETE /v1/organizations/:id", "PUT /v1/organizations/:id/settings", "POST /v1/organizations/:id/invitations", "POST /v1/organizations/:id/accept", "GET /v1/organizations/:id/resources", "POST /v1/organizations/:id/resources", "DELETE /v1/organizations/:id/members/:member"} {
		method, path, _ := strings.Cut(route, " ")
		router.HandlerFunc(method, path, a.requireActivatedUser(a.organization))
	}
}

func (a *application) organization(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := a.contextGetUser(r)
	var input organizations.Input
	path := r.URL.Path
	if r.Method != "GET" && r.Method != "DELETE" && !strings.HasSuffix(path, "/accept") {
		if err := a.readJSON(w, r, &input); err != nil {
			a.badRequestResponse(w, r, err)
			return
		}
	}
	var err error
	if raw := r.URL.Query().Get("before"); raw != "" {
		input.Before, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || input.Before < 1 {
			a.errorResponse(w, r, 422, "invalid cursor")
			return
		}
	}
	if path == "/v1/organizations" && r.Method == "GET" {
		var next int64
		var list json.RawMessage
		err := a.models.ListOrganizations(ctx, u.ID, input.Before, &list, &next)
		result := envelope{"organizations": list}
		if next > 0 {
			result["next_before"] = next
		}
		a.respond(w, r, 200, result, err)
		return
	}
	id, err := a.readIDParam(r)
	if err != nil && path != "/v1/organizations" {
		a.notFoundResponse(w, r)
		return
	}
	action := "read"
	member := httprouter.ParamsFromContext(ctx).ByName("member")
	switch {
	case path == "/v1/organizations":
		action = "create"
	case r.Method == "GET" && strings.HasSuffix(path, "/invitations"):
		action = "invites"
	case httprouter.ParamsFromContext(ctx).ByName("invite") != "":
		action = "revoke"
		member = httprouter.ParamsFromContext(ctx).ByName("invite")
	case member != "" && r.Method == "PUT":
		action = "assign"
	case strings.HasSuffix(path, "/roles"):
		action = "role"
	case member != "":
		action = "remove"
	case r.Method == "DELETE":
		action = "delete"
	case strings.HasSuffix(path, "/resources") && r.Method == "POST":
		action = "add"
	case strings.Count(path, "/") == 4:
		action = path[strings.LastIndex(path, "/")+1:]
	}
	if (action == "transfer" || action == "delete") && !a.reconfirm(w, r, u, "") {
		return
	}
	enforce := a.configuration.Features["quotas"]
	if enforce {
		var e error
		enforce, e = a.models.Enabled(r.Context(), "quotas")
		if e != nil {
			a.serverErrorResponse(w, r, e)
			return
		}
	}
	out, err := organizations.Execute(ctx, a.models, u, id, action, member, input, enforce)
	if errors.Is(err, organizations.ErrQuota) {
		a.errorResponse(w, r, 409, err.Error())
		return
	}
	if errors.Is(err, organizations.ErrDenied) {
		a.notPermittedResponse(w, r)
		return
	}
	status := 200
	result := envelope{"message": "updated"}
	if out.WaitingForSeat {
		status = 202
		result = envelope{"message": "seat pending"}
		w.Header().Set("Retry-After", "10")
	}
	if out.Record != nil {
		result = envelope{"data": out.Record}
	}
	if out.Next > 0 {
		result["next_before"] = out.Next
	}
	if out.ID != 0 {
		status = 201
		result = envelope{"id": out.ID}
	}
	a.respond(w, r, status, result, err)
}
