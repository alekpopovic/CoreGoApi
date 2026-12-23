package server

import (
	"api.codepop.co.rs/internal/jobs"
	"encoding/json"
	webpush "github.com/SherClockHolmes/webpush-go"
	"net/http"
	"strconv"
)

func (a *application) notices(w http.ResponseWriter, r *http.Request) {
	id := a.contextGetUser(r).ID
	if r.Method == "GET" {
		var before int64
		if raw := r.URL.Query().Get("before"); raw != "" {
			n, e := strconv.ParseInt(raw, 10, 64)
			if e != nil || n < 1 {
				a.errorResponse(w, r, 422, "invalid cursor")
				return
			}
			before = n
		}
		var records json.RawMessage
		err := a.models.Notices(r.Context(), id, before, &records)
		a.respond(w, r, 200, envelope{"notifications": records}, err)
		return
	}
	var input struct {
		Email   bool
		Webhook *bool
		Push    *webpush.Subscription
	}
	if err := a.readJSON(w, r, &input); err != nil {
		a.badRequestResponse(w, r, err)
		return
	}
	var sub any
	if input.Push != nil {
		if !jobs.ValidEndpoint(input.Push.Endpoint) {
			a.errorResponse(w, r, 422, "unsupported push endpoint")
			return
		}
		b, _ := json.Marshal(input.Push)
		sub = string(b)
	}
	if input.Webhook != nil && *input.Webhook {
		if _, ok := jobs.WebhookFor(id); !ok {
			a.errorResponse(w, r, 422, "webhook unavailable")
			return
		}
	}
	_, err := a.models.SavePreferences(r.Context(), id, input.Email, sub, input.Webhook)
	a.respond(w, r, 200, envelope{"message": "saved"}, err)
}

func (a *application) retryDelivery(w http.ResponseWriter, r *http.Request) {
	id, err := a.readIDParam(r)
	if err != nil {
		a.notFoundResponse(w, r)
		return
	}
	a.respond(w, r, 200, envelope{"message": "queued"}, a.models.RetryDelivery(r.Context(), id))
}
