package server

import (
	"errors"
	"net/http"
	"os"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/jobs"
	"api.codepop.co.rs/internal/validator"
)

func (app *application) createAuthenticationTokenHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Code     string `json:"code"`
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

	var attempts int
	err = app.models.LoginAttempt(r.Context(), input.Email, &attempts)
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}
	if attempts > 10 {
		app.rateLimitExceededResponse(w, r)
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
		if attempts >= 5 {
			if e := app.models.SecurityNotice(r.Context(), user.ID, "failed_signins"); e != nil {
				app.logger.Error("security notification failed")
			}
		}
		app.invalidCredentialsResponse(w, r)
		return
	}

	app.loginAccount(w, r, user, input.Code)
}
func (app *application) loginAccount(w http.ResponseWriter, r *http.Request, user *data.User, code string) {
	pair, err := app.authService().Login(r.Context(), user, code)
	if err == nil {
		var marker string
		if c, e := r.Cookie(trustedCookie); e == nil {
			marker = c.Value
		}
		if e := app.models.LogDevice(r.Context(), user, r.UserAgent(), marker, os.Getenv("NOTIFICATION_WEBHOOK") != ""); e != nil {
			app.logger.Error("device notification failed")
		}
	}
	app.credentials(w, r, pair, err)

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
	if err := jobs.Enqueue(r.Context(), app.models.DB, input.Email, scope); err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}
	if err := app.writeJSON(w, 202, envelope{"message": localize(w, r, "If eligible, you will receive an email with instructions.")}, nil); err != nil {
		app.logError(r, err)
	}
}
