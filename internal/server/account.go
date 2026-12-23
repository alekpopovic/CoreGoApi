package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"api.codepop.co.rs/internal/auth"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/users"
	"api.codepop.co.rs/internal/validator"
)

func (app *application) authService() auth.Service {
	return auth.Service{Models: app.models, Key: app.configuration.MFAKey}
}

func (app *application) respond(w http.ResponseWriter, r *http.Request, status int, body envelope, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalid):
		app.invalidCredentialsResponse(w, r)
	case errors.Is(err, data.ErrRecordNotFound):
		app.notFoundResponse(w, r)
	case errors.Is(err, data.ErrEditConflict):
		app.editConflictResponse(w, r)
	case err != nil:
		app.serverErrorResponse(w, r, err)
	default:
		if err := app.writeJSON(w, status, body, nil); err != nil {
			app.logError(r, err)
		}
	}
}
func (app *application) credentials(w http.ResponseWriter, r *http.Request, pair *data.Credentials, err error) {
	if errors.Is(err, data.ErrRecordNotFound) {
		err = auth.ErrInvalid
	}
	if err != nil {
		app.respond(w, r, 0, nil, err)
		return
	}
	app.respond(w, r, 201, envelope{"session_id": pair.SessionID, "authentication_token": pair.Access, "refresh_token": pair.Refresh}, nil)
}
func (app *application) refresh(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token string `json:"refresh_token"`
	}
	if err := app.readJSON(w, r, &input); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	if len(input.Token) != 26 {
		app.invalidCredentialsResponse(w, r)
		return
	}
	pair, err := app.authService().Rotate(r.Context(), input.Token)
	app.credentials(w, r, pair, err)
}
func (app *application) sessions(w http.ResponseWriter, r *http.Request) {
	list, err := app.models.Tokens.Sessions(r.Context(), app.contextGetUser(r).ID)
	app.respond(w, r, 200, envelope{"sessions": list}, err)
}
func (app *application) revoke(w http.ResponseWriter, r *http.Request) {
	u := app.contextGetUser(r)
	ctx := r.Context()
	err := app.models.Transaction(ctx, func(tx data.Models) error {
		var version int
		if err := tx.Users.DB.QueryRowContext(ctx, "SELECT version FROM users WHERE id=$1 FOR UPDATE", u.ID).Scan(&version); err != nil {
			return err
		}
		if r.URL.Path == "/v1/me/sessions" {
			return tx.Tokens.RevokeAll(ctx, u.ID)
		}
		var id int64
		var err error
		if r.URL.Path == "/v1/tokens/authentication" {
			id, err = tx.Tokens.SessionID(ctx, u.ID, data.ScopeAuthentication, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		} else {
			id, err = app.readIDParam(r)
			if err != nil {
				return data.ErrRecordNotFound
			}
		}
		if err != nil {
			return err
		}
		return tx.Tokens.Revoke(ctx, u.ID, id)
	})
	app.respond(w, r, 200, envelope{"message": "session revoked"}, err)
}
func (app *application) rename(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if err := app.readJSON(w, r, &input); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	u := app.contextGetUser(r)
	u.Name = strings.TrimSpace(input.Name)
	v := validator.New()
	if data.ValidateUser(v, u); !v.Valid() {
		app.failedValidationResponse(w, r, v.Errors)
		return
	}
	err := app.models.Users.Update(r.Context(), u)
	app.respond(w, r, 200, envelope{"user": u}, err)
}

type confirmation struct {
	Password string `json:"current_password"`
	New      string `json:"new_password"`
	Code     string `json:"code"`
}

func (app *application) sensitive(w http.ResponseWriter, r *http.Request) {
	var input confirmation
	if err := app.readJSON(w, r, &input); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	u := app.contextGetUser(r)
	if len(input.Password) > 72 {
		app.invalidCredentialsResponse(w, r)
		return
	}
	ok, err := u.Password.Matches(input.Password)
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}
	if !ok {
		app.invalidCredentialsResponse(w, r)
		return
	}
	ctx := r.Context()
	switch r.URL.Path {
	case "/v1/me/password":
		v := validator.New()
		if data.ValidatePasswordPlaintext(v, input.New); !v.Valid() {
			app.failedValidationResponse(w, r, v.Errors)
			return
		}
		if err = u.Password.Set(input.New); err == nil {
			err = users.SaveAndRevoke(ctx, app.models, u, data.ScopePasswordReset)
		}
	case "/v1/me":
		res, e := app.models.DB.ExecContext(ctx, "DELETE FROM users WHERE id=$1 AND version=$2", u.ID, u.Version)
		err = e
		if err == nil {
			var n int64
			n, err = res.RowsAffected()
			if n == 0 && err == nil {
				err = data.ErrEditConflict
			}
		}
	case "/v1/me/mfa":
		if len(app.configuration.MFAKey) == 0 {
			app.errorResponse(w, r, 503, "MFA is not configured")
			return
		}
		service := app.authService()
		if r.Method == http.MethodPost {
			uri, err := service.Enroll(ctx, u)
			app.respond(w, r, 201, envelope{"uri": uri}, err)
			return
		}
		err = service.SetMFA(ctx, u, input.Code, r.Method == http.MethodPut)
	}
	app.respond(w, r, 200, envelope{"message": "account updated"}, err)
}
func (app *application) listUsers(w http.ResponseWriter, r *http.Request) {
	var after int64
	if cursor := r.URL.Query().Get("after"); cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n < 0 {
			app.failedValidationResponse(w, r, map[string]string{"after": "invalid cursor"})
			return
		}
		after = n
	}
	list, err := users.List(r.Context(), app.models, after)
	app.respond(w, r, 200, envelope{"users": list}, err)
}
func (app *application) setRole(w http.ResponseWriter, r *http.Request) {
	id, err := app.readIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}
	if id == app.contextGetUser(r).ID {
		app.notPermittedResponse(w, r)
		return
	}
	var input struct {
		Role string `json:"role"`
	}
	if err = app.readJSON(w, r, &input); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	if !validator.PermittedValue(input.Role, "admin", "reader", "editor") {
		app.failedValidationResponse(w, r, map[string]string{"role": "invalid role"})
		return
	}
	err = users.SetRole(r.Context(), app.models, id, input.Role)
	app.respond(w, r, 200, envelope{"message": "role updated"}, err)
}
