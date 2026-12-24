package server

import (
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/validator"
	"strconv"
	"strings"

	"encoding/json"

	"net/http"
	"time"
)

func (a *application) profile(w http.ResponseWriter, r *http.Request) {
	u := a.contextGetUser(r)
	ctx := r.Context()
	if r.Method == "GET" {
		var settings, history json.RawMessage
		err := a.models.ExportProfile(ctx, u.ID, &settings, &history)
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
		_, err := a.models.SaveSettings(ctx, u.ID, string(b))
		a.respond(w, r, 200, envelope{"message": "saved"}, err)
		return
	}
	ok, err := u.Password.Matches(input.Password)
	if err != nil || !ok || len(input.Password) > 72 {
		a.invalidCredentialsResponse(w, r)
		return
	}
	if !a.reconfirm(w, r, u, "") {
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
		if !a.reconfirm(w, r, a.contextGetUser(r), "") {
			return
		}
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
	err = a.models.SetStatus(r.Context(), id, input.Until, deleted)
	a.respond(w, r, 200, envelope{"message": "updated"}, err)
}

func (a *application) usage(w http.ResponseWriter, r *http.Request) {
	id := a.contextGetUser(r).ID
	enforce := a.configuration.Features["quotas"]
	if enforce {
		var e error
		enforce, e = a.models.Enabled(r.Context(), "quotas")
		if e != nil {
			a.serverErrorResponse(w, r, e)
			return
		}
	}
	if raw := r.URL.Query().Get("organization"); raw != "" {
		org, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || org < 1 {
			a.errorResponse(w, r, 422, "invalid organization")
			return
		}
		l, usage, err := a.models.OrganizationUsage(r.Context(), id, org)
		a.respond(w, r, 200, envelope{"limits": l, "usage": usage, "enforced": enforce, "seat_limit_enforced": l.Name == "business" || l.Name == "enterprise"}, err)
		return
	}
	limits, e := a.models.Limits(r.Context(), id, 0)
	if e != nil {
		a.serverErrorResponse(w, r, e)
		return
	}
	usage, e := a.models.AccountUsage(r.Context(), id)
	a.respond(w, r, 200, envelope{"limits": limits, "usage": usage, "enforced": enforce}, e)
}

func (a *application) consents(w http.ResponseWriter, r *http.Request) {
	var input data.Consent
	var before int64
	if r.Method == "POST" {
		if e := a.readJSON(w, r, &input); e != nil {
			a.badRequestResponse(w, r, e)
			return
		}
		if input.Granted == nil || !validator.PermittedValue(input.Purpose, "analytics", "marketing") || strings.TrimSpace(input.Version) == "" || len(input.Version) > 64 {
			a.errorResponse(w, r, 422, "invalid consent")
			return
		}
	} else if raw := r.URL.Query().Get("before"); raw != "" {
		n, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || n < 1 {
			a.errorResponse(w, r, 422, "invalid cursor")
			return
		}
		before = n
	}
	events, e := a.models.ConsentHistory(r.Context(), a.contextGetUser(r).ID, before, input)
	a.respond(w, r, 200, envelope{"consents": events}, e)
}

func (a *application) securityEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	events, err := a.models.SecurityEvents(r.Context(), a.contextGetUser(r).ID)
	a.respond(w, r, 200, envelope{"events": events}, err)
}
