package server

import (
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/validator"

	"encoding/json"

	"net/http"
	"time"
)

func (a *application) profile(w http.ResponseWriter, r *http.Request) {
	u := a.contextGetUser(r)
	ctx := r.Context()
	if r.Method == "GET" {
		var settings, history json.RawMessage
		err := a.models.DB.QueryRowContext(ctx, `SELECT settings,coalesce((SELECT jsonb_agg(jsonb_build_object('device',device,'at',created_at) ORDER BY id DESC) FROM login_history WHERE user_id=$1),'[]') FROM users WHERE id=$1`, u.ID).Scan(&settings, &history)
		a.respond(w, r, 200, envelope{"user": u, "settings": settings, "logins": history}, err)
		return
	}
	var input struct {
		Avatar   string
		Locale   string
		Email    string
		Token    string
		Password string
	}
	if err := a.readJSON(w, r, &input); err != nil {
		a.badRequestResponse(w, r, err)
		return
	}
	if r.URL.Path == "/v1/me/settings" {
		b, _ := json.Marshal(envelope{"locale": input.Locale, "avatar": input.Avatar})
		_, err := a.models.DB.ExecContext(ctx, "UPDATE users SET settings=$2 WHERE id=$1", u.ID, string(b))
		a.respond(w, r, 200, envelope{"message": "saved"}, err)
		return
	}
	ok, err := u.Password.Matches(input.Password)
	if err != nil || !ok || len(input.Password) > 72 {
		a.invalidCredentialsResponse(w, r)
		return
	}
	if r.Method == "POST" {
		v := validator.New()
		data.ValidateEmail(v, input.Email)
		if !v.Valid() {
			a.failedValidationResponse(w, r, v.Errors)
			return
		}
		err = a.models.QueueEmail(ctx, u, input.Email)
	} else {
		err = a.models.ConfirmEmail(ctx, u, input.Token)
	}
	a.respond(w, r, 200, envelope{"message": "email request processed"}, err)
}
func (a *application) status(w http.ResponseWriter, r *http.Request) {
	id, err := a.readIDParam(r)
	if err != nil || id == a.contextGetUser(r).ID {
		a.notPermittedResponse(w, r)
		return
	}
	var input struct {
		State string
		Until *time.Time
	}
	if err = a.readJSON(w, r, &input); err != nil {
		a.badRequestResponse(w, r, err)
		return
	}
	var deleted *time.Time
	switch input.State {
	case "active":
		input.Until = nil
	case "deleted":
		now := time.Now()
		deleted = &now
	case "locked":
		until := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		input.Until = &until
	case "suspended":
		if input.Until == nil || input.Until.Before(time.Now()) {
			a.errorResponse(w, r, 422, "future until required")
			return
		}
	default:
		a.errorResponse(w, r, 422, "invalid state")
		return
	}
	err = a.models.Transaction(r.Context(), func(m data.Models) error {
		res, e := m.Users.DB.ExecContext(r.Context(), "UPDATE users SET suspended_until=$2,deleted_at=$3,version=version+1 WHERE id=$1", id, input.Until, deleted)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return data.ErrRecordNotFound
		}
		_, e = m.Users.DB.ExecContext(r.Context(), "DELETE FROM tokens WHERE user_id=$1", id)
		return e
	})
	a.respond(w, r, 200, envelope{"message": "updated"}, err)
}
