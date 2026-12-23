package server

import (
	"api.codepop.co.rs/internal/billing"
	"errors"
	"net/http"
)

func (a *application) billing(w http.ResponseWriter, r *http.Request) {
	s := billing.Service{Models: a.models, Config: a.configuration.Paddle}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/v1/webhooks/paddle" {
		err := s.Receive(r)
		switch {
		case errors.Is(err, billing.ErrSignature):
			a.errorResponse(w, r, 401, "invalid signature")
		case errors.Is(err, billing.ErrPayload):
			a.badRequestResponse(w, r, err)
		default:
			a.respond(w, r, 200, envelope{"message": "received"}, err)
		}
		return
	}
	u := a.contextGetUser(r)
	if r.Method == "GET" {
		sub, err := a.models.Subscription(r.Context(), u.ID)
		a.respond(w, r, 200, envelope{"subscription": sub}, err)
		return
	}
	url, err := s.Checkout(r.Context(), u)
	if errors.Is(err, billing.ErrProvider) {
		a.errorResponse(w, r, 503, "sandbox checkout unavailable")
		return
	}
	a.respond(w, r, 200, envelope{"checkout_url": url}, err)
}
