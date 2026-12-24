package server

import (
	"api.codepop.co.rs/internal/billing"
	"api.codepop.co.rs/internal/data"
	"context"
	"crypto/rand"
	_ "embed"
	"github.com/julienschmidt/httprouter"
	"html"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

//go:embed dashboard.html
var dashboardHTML string

func (a *application) dashboardPage(w http.ResponseWriter, r *http.Request) {
	nonce := rand.Text()
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; connect-src 'self'; worker-src blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	page := strings.ReplaceAll(dashboardHTML, "NONCE", nonce)
	if a.configuration.Brand != "" {
		page = strings.ReplaceAll(page, "CoreGoApi", html.EscapeString(a.configuration.Brand))
	}
	_, _ = io.WriteString(w, page)
}
func (a *application) dashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	summary, err := a.models.Dashboard(r.Context())
	a.respond(w, r, 200, envelope{"summary": summary}, err)
}

func (a *application) adminSection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	section := httprouter.ParamsFromContext(r.Context()).ByName("section")
	ctx := r.Context()
	if r.Method == "GET" {
		if section == "filters" {
			rows, e := a.models.Filters(ctx, a.contextGetUser(r).ID)
			a.respond(w, r, 200, envelope{"rows": rows}, e)
			return
		}
		if section == "account" || section == "capacity" {
			id, e := strconv.ParseInt(r.URL.Query().Get("q"), 10, 64)
			if id < 1 || e != nil {
				a.errorResponse(w, r, 422, "positive ID required")
				return
			}
			if section == "account" {
				detail, e := a.models.AccountActivity(ctx, id)
				a.respond(w, r, 200, envelope{"account": detail}, e)
			} else {
				limits, usage, e := a.models.TeamCapacity(ctx, id)
				a.respond(w, r, 200, envelope{"limits": limits, "usage": usage}, e)
			}
			return
		}
		if section == "health" {
			a.serviceStatus(w, r)
			return
		}
		if section == "features" {
			flags := map[string]bool{}
			for _, name := range []string{"api-keys", "billing", "quotas"} {
				if a.configuration.Features[name] {
					enabled, e := a.models.Enabled(ctx, name)
					if e != nil {
						a.serverErrorResponse(w, r, e)
						return
					}
					flags[name] = enabled
				}
			}
			a.respond(w, r, 200, envelope{"features": flags}, nil)
			return
		}
		if section == "endpoints" {
			a.respond(w, r, 200, envelope{"endpoints": a.metrics.endpoints(), "slow_sql": counters(&a.metrics.slow)}, nil)
			return
		}
		if section == "performance" {
			buckets := make([]uint64, len(limits))
			for i := range buckets {
				buckets[i] = a.metrics.buckets[i].Load()
			}
			a.respond(w, r, 200, envelope{"bounds": limits, "counts": buckets, "requests": a.metrics.total.Load(), "errors": a.metrics.errors.Load()}, nil)
			return
		}
		qs := r.URL.Query()
		filter := data.AdminFilter{Query: qs.Get("q"), State: qs.Get("state"), From: qs.Get("from"), To: qs.Get("to")}
		if !filter.Valid() || len(qs.Get("after_subscription")) > 128 {
			a.errorResponse(w, r, 422, "filter is too long")
			return
		}
		var after int64
		if raw := qs.Get("after"); raw != "" {
			n, e := strconv.ParseInt(raw, 10, 64)
			if e != nil || n < 0 {
				a.errorResponse(w, r, 422, "invalid cursor")
				return
			}
			after = n
		}
		rows, e := a.models.AdminRows(ctx, section, qs.Get("q"), qs.Get("state"), after, qs.Get("after_subscription"), filter)
		a.respond(w, r, 200, envelope{"rows": rows}, e)
		return
	}
	var input struct {
		Filter          data.AdminFilter
		IDs             []int64
		Action          string
		Code, Discount  string
		Payment, Reason string
		Item            string
		Amount          int64
		Owner           int64
		Limits          data.Limits
		ID              int64
		Name            string
		Enabled         *bool
	}
	if e := a.readJSON(w, r, &input); e != nil {
		a.badRequestResponse(w, r, e)
		return
	}
	configure := func(apply func(data.Models) error) error {
		return a.models.Configure(ctx, a.contextGetUser(r).ID, apply)
	}
	switch section {
	case "filters":
		f := input.Filter
		if !f.Valid() || strings.TrimSpace(f.Label) == "" || (input.Action != "save" && input.Action != "remove") {
			a.errorResponse(w, r, 422, "invalid filter")
			return
		}
		if input.Action == "save" {
			switch f.Section {
			case "subscriptions", "monthly", "organizations", "queue", "deliveries", "coupons", "users":
			default:
				a.errorResponse(w, r, 422, "unsupported filter")
				return
			}
		}
		a.respond(w, r, 200, envelope{"message": "updated"}, a.models.SaveFilter(ctx, a.contextGetUser(r).ID, f, input.Action == "remove"))
		return
	case "review":
		if !a.configuration.Features["billing"] {
			a.notFoundResponse(w, r)
			return
		}
		if !a.reconfirm(w, r, a.contextGetUser(r), "") {
			return
		}
		s := billing.Service{Models: a.models, Config: a.configuration.Paddle}
		err := s.Recheck(ctx, input.Name)
		if err == billing.ErrPlan {
			a.errorResponse(w, r, 422, "invalid review target")
			return
		}
		if err == billing.ErrProvider {
			a.errorResponse(w, r, 503, "sandbox unavailable")
			return
		}
		a.respond(w, r, 200, envelope{"message": "checked"}, err)
		return
	case "bulk":
		if len(input.IDs) < 1 || len(input.IDs) > 50 || (input.Action != "lock" && input.Action != "unlock" && input.Action != "revoke") {
			a.errorResponse(w, r, 422, "expected 1-50 accounts and lock, unlock or revoke")
			return
		}
		u := a.contextGetUser(r)
		for _, id := range input.IDs {
			if id == u.ID {
				a.notPermittedResponse(w, r)
				return
			}
		}
		if !a.reconfirm(w, r, u, "") {
			return
		}
		a.respond(w, r, 200, envelope{"message": "updated"}, a.models.BulkAccounts(ctx, u.ID, input.IDs, input.Action))
		return
	case "coupons":
		if !a.configuration.Features["billing"] {
			a.notFoundResponse(w, r)
			return
		}
		if input.Enabled == nil {
			a.errorResponse(w, r, 422, "enabled required")
			return
		}
		if !a.reconfirm(w, r, a.contextGetUser(r), "") {
			return
		}
		err := configure(func(tx data.Models) error { return tx.SaveCoupon(ctx, input.Code, input.Discount, *input.Enabled) })
		if err == data.ErrCoupon {
			a.errorResponse(w, r, 422, err.Error())
			return
		}
		a.respond(w, r, 200, envelope{"message": "saved"}, err)
		return
	case "refunds":
		if !a.configuration.Features["billing"] {
			a.notFoundResponse(w, r)
			return
		}
		if !strings.HasPrefix(input.Payment, "txn_") || len(strings.TrimSpace(input.Reason)) < 3 || len(input.Reason) > 200 {
			a.errorResponse(w, r, 422, "invalid refund")
			return
		}
		if !a.reconfirm(w, r, a.contextGetUser(r), "") {
			return
		}
		s := billing.Service{Models: a.models, Config: a.configuration.Paddle}
		e := s.Adjust(ctx, input.Payment, input.Reason, a.contextGetUser(r).ID, input.Item, input.Amount, r.Header.Get("Idempotency-Key"))
		if e == billing.ErrRefundRejected {
			a.errorResponse(w, r, 422, e.Error())
			return
		}
		if e == billing.ErrPlan {
			a.errorResponse(w, r, 422, "partial refund requires item and positive amount in minor units")
			return
		}
		if e == billing.ErrProvider {
			a.errorResponse(w, r, 503, "sandbox unavailable")
			return
		}
		a.respond(w, r, 200, envelope{"message": "submitted"}, e)
		return
	case "webhooks":
		if !a.configuration.Features["billing"] || input.ID < 1 {
			a.notFoundResponse(w, r)
			return
		}
		s := billing.Service{Models: a.models, Config: a.configuration.Paddle}
		a.respond(w, r, 200, envelope{"message": "received"}, s.Replay(ctx, input.ID))
		return
	case "keys", "sessions":
		if input.Owner < 1 || input.ID < 1 {
			a.badRequestResponse(w, r, data.ErrRecordNotFound)
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		var e error
		if section == "keys" {
			e = a.models.RevokeKey(ctx, input.Owner, input.ID)
		} else {
			e = a.models.Tokens.Revoke(ctx, input.Owner, input.ID)
		}
		a.respond(w, r, 200, envelope{"message": "revoked"}, e)
		return
	case "plans":
		l := input.Limits
		if l.Name == "" || l.Bytes < 1 || l.Members < 1 || l.Resources < 1 || l.Organizations < 1 || l.Members > 2147483647 || l.Resources > 2147483647 || l.Organizations > 2147483647 {
			a.errorResponse(w, r, 422, "invalid limits")
			return
		}
		a.respond(w, r, 200, envelope{"message": "updated"}, configure(func(tx data.Models) error { return tx.UpdateLimits(ctx, l) }))
		return
	case "feature":
		if input.Enabled == nil || !a.configuration.Features[input.Name] || input.Name == "dashboard" {
			a.errorResponse(w, r, 422, "invalid feature")
			return
		}
	case "organization":
		if strings.TrimSpace(input.Name) == "" || len(input.Name) > 150 || input.ID < 1 {
			a.errorResponse(w, r, 422, "invalid organization")
			return
		}
	case "activate":
		if input.ID < 1 || input.ID == a.contextGetUser(r).ID || input.Name != "" {
			a.notPermittedResponse(w, r)
			return
		}
	default:
		a.notFoundResponse(w, r)
		return
	}
	err := configure(func(tx data.Models) error {
		return tx.Control(ctx, section, input.Name, input.ID, input.Enabled != nil && *input.Enabled)
	})
	a.respond(w, r, 200, envelope{"message": "updated"}, err)
}

func (a *application) serviceStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	services := map[string]string{"postgres": "unavailable", "redis": "disabled", "smtp_tcp": "disabled", "paddle_sync": "disabled"}
	if a.models.DB.PingContext(ctx) == nil {
		services["postgres"] = "ready"
	}
	if a.cache != nil {
		services["redis"] = "unavailable"
		if a.cache.Ping(ctx).Err() == nil {
			services["redis"] = "ready"
		}
	}
	if a.configuration.Features["billing"] {
		status, e := a.models.SyncHealth(ctx)
		if e != nil {
			status = "unavailable"
		}
		services["paddle_sync"] = status
	}
	if cfg := a.configuration.SMTP; cfg.Host != "" && cfg.Port > 0 {
		services["smtp_tcp"] = "unavailable"
		c, e := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)))
		if e == nil {
			_ = c.Close()
			services["smtp_tcp"] = "reachable"
		}
	}
	a.respond(w, r, 200, envelope{"services": services}, nil)
}
