package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/validator"
)

func (app *application) createAuthenticationTokenHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	err := app.readJSON(w, r, &input)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	v := validator.New()

	data.ValidateEmail(v, input.Email)
	data.ValidatePasswordPlaintext(v, input.Password)

	if !v.Valid() {
		app.failedValidationResponse(w, r, v.Errors)
		return
	}

	user, err := app.models.Users.GetByEmail(r.Context(), input.Email)
	if err != nil {
		switch {
		case errors.Is(err, data.ErrRecordNotFound):
			app.invalidCredentialsResponse(w, r)
		default:
			app.serverErrorResponse(w, r, err)
		}
		return
	}

	match, err := user.Password.Matches(input.Password)
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}

	if !match {
		app.invalidCredentialsResponse(w, r)
		return
	}

	token, err := app.models.Tokens.New(r.Context(), user.ID, 24*time.Hour, data.ScopeAuthentication)
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}

	err = app.writeJSON(w, http.StatusCreated, envelope{"authentication_token": token}, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) createPasswordResetTokenHandler(w http.ResponseWriter, r *http.Request) {
	app.requestToken(w, r, data.ScopePasswordReset)
}
func (app *application) createActivationTokenHandler(w http.ResponseWriter, r *http.Request) {
	app.requestToken(w, r, data.ScopeActivation)
}

func (app *application) requestToken(w http.ResponseWriter, r *http.Request, scope string) {
	var input struct {
		Email string `json:"email"`
	}
	if err := app.readJSON(w, r, &input); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	v := validator.New()
	if data.ValidateEmail(v, input.Email); !v.Valid() {
		app.failedValidationResponse(w, r, v.Errors)
		return
	}
	// Do the lookup after scheduling to give all valid addresses the same response.
	app.background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		u, err := app.models.Users.GetByEmail(ctx, input.Email)
		if errors.Is(err, data.ErrRecordNotFound) {
			return
		}
		if err != nil {
			app.logger.Print("account lookup failed")
			return
		}
		if u.Activated != (scope == data.ScopePasswordReset) {
			return
		}
		ttl, tpl, key := 45*time.Minute, "token_password_reset.tmpl", "passwordResetToken"
		if scope == data.ScopeActivation {
			ttl, tpl, key = 72*time.Hour, "token_activation.tmpl", "activationToken"
		}
		token, err := app.models.Tokens.New(ctx, u.ID, ttl, scope)
		if err != nil {
			app.logger.Print("token creation failed")
			return
		}
		if err := app.mailer.Send(u.Email, tpl, map[string]any{key: token.Plaintext}); err != nil {
			app.logger.Print("token email delivery failed")
		}
	})
	if err := app.writeJSON(w, 202, envelope{"message": "If eligible, you will receive an email with instructions."}, nil); err != nil {
		app.logError(r, err)
	}
}
