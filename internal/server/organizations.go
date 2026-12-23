package server

import (
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/validator"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/julienschmidt/httprouter"
	"net/http"
	"strings"
)

func (a *application) organizationRoutes(router *httprouter.Router) {
	for _, route := range []string{"GET /v1/organizations", "POST /v1/organizations", "GET /v1/organizations/:id", "DELETE /v1/organizations/:id", "PUT /v1/organizations/:id/settings", "POST /v1/organizations/:id/invitations", "POST /v1/organizations/:id/accept", "GET /v1/organizations/:id/resources", "POST /v1/organizations/:id/resources", "DELETE /v1/organizations/:id/members/:member"} {
		method, path, _ := strings.Cut(route, " ")
		router.HandlerFunc(method, path, a.requireActivatedUser(a.organization))
	}
}

var errDenied = errors.New("membership required")

func (a *application) organization(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := a.contextGetUser(r)
	var input struct {
		Name, Email, Role string
		Settings, Payload json.RawMessage
	}
	path := r.URL.Path
	if r.Method != "GET" && r.Method != "DELETE" && !strings.HasSuffix(path, "/accept") {
		if err := a.readJSON(w, r, &input); err != nil {
			a.badRequestResponse(w, r, err)
			return
		}
	}
	if path == "/v1/organizations" && r.Method == "GET" {
		var list json.RawMessage
		err := a.models.DB.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'name',name,'role',role)),'[]') FROM organizations JOIN members ON id=org_id WHERE user_id=$1`, u.ID).Scan(&list)
		a.respond(w, r, 200, envelope{"organizations": list}, err)
		return
	}
	id, err := a.readIDParam(r)
	if err != nil && path != "/v1/organizations" {
		a.notFoundResponse(w, r)
		return
	}
	var record json.RawMessage
	status := 200
	result := envelope{"message": "updated"}
	err = a.models.Transaction(ctx, func(tx data.Models) error {
		db := tx.Users.DB
		if path == "/v1/organizations" {
			if strings.TrimSpace(input.Name) == "" {
				return data.ErrEditConflict
			}
			if e := db.QueryRowContext(ctx, "INSERT INTO organizations(name,owner_id) VALUES($1,$2) RETURNING id", input.Name, u.ID).Scan(&id); e != nil {
				return e
			}
			_, e := db.ExecContext(ctx, "INSERT INTO members VALUES($1,$2,'owner')", id, u.ID)
			status = 201
			result = envelope{"id": id}
			return e
		}
		if strings.HasSuffix(path, "/accept") {
			var role string
			if e := db.QueryRowContext(ctx, "DELETE FROM invitations WHERE org_id=$1 AND email=$2 AND expiry>now() RETURNING role", id, u.Email).Scan(&role); e != nil {
				return e
			}
			_, e := db.ExecContext(ctx, "INSERT INTO members VALUES($1,$2,$3) ON CONFLICT DO NOTHING", id, u.ID, role)
			return e
		}
		var role string
		if e := db.QueryRowContext(ctx, "SELECT role FROM members WHERE org_id=$1 AND user_id=$2 FOR SHARE", id, u.ID).Scan(&role); e != nil {
			return e
		}
		if _, e := db.ExecContext(ctx, "SELECT set_config('corego.org',$1::bigint::text,true)", id); e != nil {
			return e
		}
		if strings.HasSuffix(path, "/resources") {
			if r.Method == "GET" {
				return db.QueryRowContext(ctx, "SELECT coalesce(jsonb_agg(item),'[]') FROM (SELECT id,payload FROM resources WHERE org_id=$1 ORDER BY id DESC LIMIT 100) item", id).Scan(&record)
			}
			if role == "reader" || len(input.Payload) == 0 {
				return errDenied
			}
			var resource int64
			e := db.QueryRowContext(ctx, "INSERT INTO resources(org_id,payload) VALUES($1,$2) RETURNING id", id, string(input.Payload)).Scan(&resource)
			status = 201
			result = envelope{"id": resource}
			return e
		}
		if r.Method == "GET" {
			return db.QueryRowContext(ctx, "SELECT jsonb_build_object('id',id,'name',name,'settings',settings,'role',$2::text) FROM organizations WHERE id=$1", id, role).Scan(&record)
		}
		if role != "owner" {
			return errDenied
		}
		switch {
		case strings.HasSuffix(path, "/settings"):
			if len(input.Settings) == 0 {
				return data.ErrEditConflict
			}
			_, e := db.ExecContext(ctx, "UPDATE organizations SET settings=$2 WHERE id=$1", id, string(input.Settings))
			return e
		case strings.HasSuffix(path, "/invitations"):
			if !validator.PermittedValue(input.Role, "reader", "editor") || !validator.Matches(input.Email, validator.EmailRX) {
				return data.ErrEditConflict
			}
			_, e := db.ExecContext(ctx, `INSERT INTO invitations(org_id,email,role) VALUES($1,$2,$3) ON CONFLICT(org_id,email) DO UPDATE SET role=$3,expiry=excluded.expiry`, id, input.Email, input.Role)
			return e
		case r.Method == "DELETE" && httprouter.ParamsFromContext(ctx).ByName("member") == "":
			_, e := db.ExecContext(ctx, "DELETE FROM organizations WHERE id=$1 AND owner_id=$2", id, u.ID)
			return e
		default:
			member := httprouter.ParamsFromContext(ctx).ByName("member")
			_, e := db.ExecContext(ctx, "DELETE FROM members WHERE org_id=$1 AND user_id::text=$2 AND role<>'owner'", id, member)
			return e
		}
	})
	if errors.Is(err, errDenied) {
		a.notPermittedResponse(w, r)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = data.ErrRecordNotFound
	}
	if record != nil {
		result = envelope{"data": record}
	}
	a.respond(w, r, status, result, err)
}
