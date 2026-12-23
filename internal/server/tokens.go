package server

import (
	"errors"
	"net/http"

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
	err = app.models.DB.QueryRowContext(r.Context(), `INSERT INTO login_attempts VALUES(lower($1),now(),1)
 ON CONFLICT(account) DO UPDATE SET attempts=CASE WHEN login_attempts.started<now()-interval '10 minutes' THEN 1 ELSE login_attempts.attempts+1 END,
 started=CASE WHEN login_attempts.started<now()-interval '10 minutes' THEN now() ELSE login_attempts.started END RETURNING attempts`, input.Email).Scan(&attempts)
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
		app.invalidCredentialsResponse(w, r)
		return
	}

	pair, err := app.authService().Login(r.Context(), user, input.Code)
	if err == nil {
		if e := jobs.NewDevice(r.Context(), app.models.DB, user.ID, r.UserAgent()); e != nil {
			app.logger.Error("device notification failed")
		}
		_, _ = app.models.DB.ExecContext(r.Context(), "INSERT INTO login_history(user_id,device) VALUES($1,$2)", user.ID, r.UserAgent())
		_, _ = app.models.DB.ExecContext(r.Context(), "DELETE FROM login_attempts WHERE account=lower($1)", input.Email)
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
	if err := app.writeJSON(w, 202, envelope{"message": "If eligible, you will receive an email with instructions."}, nil); err != nil {
		app.logError(r, err)
	}
}
