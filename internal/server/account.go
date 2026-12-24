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
	return auth.Service{Models: app.models, Brand: app.configuration.Brand, Key: app.configuration.MFAKey, Previous: app.configuration.PreviousMFAKey}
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
		if msg, ok := body["message"]; ok {
			body["message"] = localize(w, r, msg)
		}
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
		if err := tx.Users.Lock(ctx, u); err != nil {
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
	if r.URL.Path != "/v1/me/mfa" && !app.reconfirm(w, r, u, input.Code) {
		return
	}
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
		err = app.models.DeleteAccount(ctx, u)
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
		var codes []string
		err = service.SetMFA(ctx, u, input.Code, r.Method == http.MethodPut, &codes)
		if err == nil && len(codes) > 0 {
			app.respond(w, r, 200, envelope{"recovery_codes": codes}, nil)
			return
		}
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
		Role  string   `json:"role"`
		Roles []string `json:"roles"`
	}
	if err = app.readJSON(w, r, &input); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	if input.Role != "" {
		input.Roles = append(input.Roles, input.Role)
	}
	if len(input.Roles) == 0 {
		app.failedValidationResponse(w, r, map[string]string{"roles": "required"})
		return
	}
	err = users.SetRoles(r.Context(), app.models, app.contextGetUser(r).ID, id, input.Roles)
	if errors.Is(err, users.ErrRole) {
		app.failedValidationResponse(w, r, map[string]string{"role": "invalid role"})
		return
	}

	app.respond(w, r, 200, envelope{"message": "role updated"}, err)
}

func (app *application) createRole(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name        string
		Permissions []string
	}
	if err := app.readJSON(w, r, &input); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	if len(input.Permissions) == 0 || len(input.Name) > 60 || strings.TrimSpace(input.Name) == "" {
		app.errorResponse(w, r, 422, "name and permissions required")
		return
	}
	err := app.models.CreateRole(r.Context(), input.Name, input.Permissions)
	if errors.Is(err, users.ErrRole) {
		app.errorResponse(w, r, 422, "invalid permissions")
		return
	}
	app.respond(w, r, 201, envelope{"role": input.Name}, err)
}

func (app *application) retryJob(w http.ResponseWriter, r *http.Request) {
	id, err := app.readIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}
	result, err := app.models.RetryMail(r.Context(), id)
	if err == nil {
		if n, _ := result.RowsAffected(); n == 0 {
			err = data.ErrRecordNotFound
		}
	}
	app.respond(w, r, 200, envelope{"message": "queued"}, err)
}

func (a *application) reconfirm(w http.ResponseWriter, r *http.Request, u *data.User, code string) bool {
	if code == "" {
		code = r.Header.Get("X-MFA-Code")
	}
	if err := a.authService().Reconfirm(r.Context(), u, code); err != nil {
		if errors.Is(err, auth.ErrInvalid) {
			w.Header().Set("X-MFA-Required", "true")
			a.errorResponse(w, r, 401, "fresh MFA code required")
		} else {
			a.serverErrorResponse(w, r, err)
		}
		return false
	}
	return true
}
