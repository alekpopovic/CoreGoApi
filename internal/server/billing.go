package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/data"
	"errors"
	"github.com/julienschmidt/httprouter"
	"net/http"
	"strconv"
	"time"
)

func (a *application) billing(w http.ResponseWriter, r *http.Request) {
	s := billing.Service{Breaker: &a.paddleReads, Models: a.models, Config: a.configuration.Paddle}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/v1/webhooks/paddle" {
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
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
	enabled, checkErr := a.models.Enabled(r.Context(), "billing")
	if checkErr != nil {
		a.serverErrorResponse(w, r, checkErr)
		return
	}
	if !enabled && r.URL.Path == "/v1/me/checkout" {
		a.notFoundResponse(w, r)
		return
	}
	u := a.contextGetUser(r)
	if raw := r.URL.Query().Get("organization"); raw != "" {
		id, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || id < 1 {
			a.errorResponse(w, r, 422, "invalid organization")
			return
		}
		if e = a.models.BillingOwner(r.Context(), id, u.ID); e != nil {
			a.respond(w, r, 0, nil, e)
			return
		}
		s.Organization = id
	}
	if r.Method == "GET" && r.URL.Path == "/v1/me/subscription" {
		sub, err := a.models.ScopedSubscription(r.Context(), u.ID, s.Organization)
		sub.Plan = s.PlanName(sub.Price)
		a.respond(w, r, 200, envelope{"subscription": sub}, err)
		return
	}
	if r.URL.Path == "/v1/me/subscription/changes" {
		var before int64
		if v := r.URL.Query().Get("before"); v != "" {
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil || n < 1 {
				a.errorResponse(w, r, 422, "invalid cursor")
				return
			}
			before = n
		}
		list, e := a.models.ChangeHistory(r.Context(), u.ID, s.Organization, before)
		a.respond(w, r, 200, envelope{"changes": list}, e)
		return
	}
	if r.URL.Path == "/v1/me/subscription/history" {
		history, e := a.models.SubscriptionHistory(r.Context(), u.ID, s.Organization)
		a.respond(w, r, 200, envelope{"history": history}, e)
		return
	}
	if r.URL.Path == "/v1/me/subscription/auto-seats" || r.URL.Path == "/v1/me/subscription/schedule" {
		var options struct{ Enabled *bool }
		if r.Method == "PUT" {
			if err := a.readJSON(w, r, &options); err != nil {
				a.badRequestResponse(w, r, err)
				return
			}
			if options.Enabled == nil || s.Organization == 0 {
				a.errorResponse(w, r, 422, "organization and enabled required")
				return
			}
		}
		if !a.reconfirm(w, r, u, "") {
			return
		}
		a.respond(w, r, 200, envelope{"message": "updated"}, a.models.ChangeOptions(r.Context(), u.ID, s.Organization, options.Enabled))
		return
	}
	preview := r.URL.Path == "/v1/me/subscription/preview"
	if preview || r.Method == "PUT" || r.URL.Path == "/v1/me/checkout" {
		var input struct {
			Plan, Coupon string
			Seats        *int
			Effective    *time.Time `json:"effective_at"`
			SkipTrial    bool       `json:"skip_trial"`
		}
		if r.ContentLength != 0 {
			if err := a.readJSON(w, r, &input); err != nil {
				a.badRequestResponse(w, r, err)
				return
			}
		}
		if (preview || r.Method == "PUT") && (input.Plan == "" || input.Coupon != "") {
			a.errorResponse(w, r, 422, "plan required")
			return
		}
		var err error
		s.SkipTrial = preview || input.SkipTrial || r.Method == "PUT"
		if input.Coupon != "" {
			discount, found, e := a.models.Coupon(r.Context(), input.Coupon)
			if e != nil {
				a.serverErrorResponse(w, r, e)
				return
			}
			if found {
				s.Config.Coupon = input.Coupon
				s.Config.Discount = discount
			}
		}
		s, err = s.Select(input.Plan, input.Coupon)
		if input.Seats != nil {
			s.Seats = *input.Seats
			if s.Seats < 1 || s.Seats > 1000 || !s.ByMember {
				err = billing.ErrPlan
			}
		}
		if err == nil && input.Effective != nil {
			if r.Method != "PUT" {
				a.errorResponse(w, r, 422, "effective_at requires a plan change")
				return
			}
			if !a.reconfirm(w, r, u, "") {
				return
			}
			e := s.Schedule(r.Context(), u, input.Plan, *input.Effective)
			if errors.Is(e, billing.ErrPlan) || errors.Is(e, billing.ErrSeats) {
				a.errorResponse(w, r, 422, "invalid date, plan or seat count")
				return
			}
			a.respond(w, r, 200, envelope{"change": "scheduled"}, e)
			return
		}
		if err != nil {
			a.errorResponse(w, r, 422, err.Error())
			return
		}
	}
	pause := r.URL.Path == "/v1/me/subscription/pause"
	resume := r.URL.Path == "/v1/me/subscription/resume"
	uncancel := r.URL.Path == "/v1/me/subscription/uncancel"
	if (pause || resume || uncancel || r.Method == "PUT" || r.Method == "DELETE") && !a.reconfirm(w, r, u, "") {
		return
	}
	if r.URL.Path != "/v1/me/checkout" {
		action := "payments"
		invoice := httprouter.ParamsFromContext(r.Context()).ByName("invoice")
		switch {
		case pause:
			action = "pause"
		case resume:
			action = "resume"
		case uncancel:
			action = "uncancel"
		case preview:
			action = "preview"
		case invoice != "":
			action = "invoice"
		case r.Method == "PUT":
			action = "change"
		case r.Method == "DELETE":
			action = "cancel"
		case r.Method == "POST":
			action = "portal"
		}
		if action == "payments" {
			invoice = r.URL.Query().Get("before")
		}
		result, e := s.Manage(r.Context(), u, action, invoice)
		if errors.Is(e, billing.ErrSeats) {
			a.errorResponse(w, r, 422, e.Error())
			return
		}
		if errors.Is(e, billing.ErrProvider) {
			a.errorResponse(w, r, 503, "sandbox unavailable")
			return
		}
		a.respond(w, r, 200, envelope{action: result}, e)
		return
	}
	url, err := s.Checkout(r.Context(), u)
	if errors.Is(err, data.ErrTrialUsed) {
		a.errorResponse(w, r, 409, err.Error())
		return
	}
	if errors.Is(err, billing.ErrSeats) {
		a.errorResponse(w, r, 422, err.Error())
		return
	}
	if errors.Is(err, billing.ErrProvider) {
		a.errorResponse(w, r, 503, "sandbox checkout unavailable")
		return
	}
	a.respond(w, r, 200, envelope{"checkout_url": url}, err)
}
