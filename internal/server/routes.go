package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/julienschmidt/httprouter"

	"api.codepop.co.rs/docs"
)

var modules []func(*application, *httprouter.Router)

func (app *application) routes() http.Handler {
	router := httprouter.New()
	for _, mount := range modules {
		mount(app, router)
	}
	app.organizationRoutes(router)
	app.passkeyRoutes(router)
	for _, method := range []string{"POST", "PUT"} {
		router.HandlerFunc(method, "/v1/me/uploads", app.requireActivatedUser(app.staging))
	}
	for _, method := range []string{"GET", "POST"} {
		router.HandlerFunc(method, "/v1/me/consents", app.requireActivatedUser(app.consents))
	}
	router.HandlerFunc("POST", "/v1/me/exports", app.requireActivatedUser(app.export))
	router.HandlerFunc("GET", "/v1/me/exports/:id", app.requireActivatedUser(app.export))
	router.HandlerFunc("GET", "/v1/me/security", app.requireActivatedUser(app.securityEvents))
	router.HandlerFunc("GET", "/v1/me/usage", app.requireActivatedUser(app.usage))
	for _, method := range []string{"GET", "POST"} {
		router.HandlerFunc(method, "/v1/me/devices", app.requireActivatedUser(app.devices))
	}
	router.HandlerFunc("DELETE", "/v1/me/devices/:id", app.requireActivatedUser(app.devices))
	if app.configuration.Features["dashboard"] {
		router.HandlerFunc("GET", "/admin", app.dashboardPage)
		for _, method := range []string{"GET", "PUT"} {
			router.HandlerFunc(method, "/v1/admin/console/:section", app.operator(app.adminSection))
		}
		router.HandlerFunc("GET", "/v1/admin/overview", app.requirePermission("users:manage", app.dashboard))
	}
	if app.configuration.Environment == "development" && app.configuration.DemoBilling && !app.configuration.Features["billing"] {
		for _, path := range []string{"subscription", "subscription/history", "payments"} {
			router.HandlerFunc("GET", "/v1/me/"+path, app.requireActivatedUser(app.billing))
		}
	}
	if app.configuration.Features["billing"] {
		for _, route := range []struct{ method, path string }{{"GET", "subscription/changes"}, {"GET", "subscription/history"}, {"POST", "subscription/preview"}, {"POST", "subscription/pause"}, {"POST", "subscription/resume"}, {"POST", "subscription/uncancel"}, {"DELETE", "subscription/schedule"}, {"PUT", "subscription/auto-seats"}, {"GET", "payments"}, {"GET", "payments/:invoice"}, {"POST", "portal"}, {"PUT", "subscription"}, {"DELETE", "subscription"}} {
			router.HandlerFunc(route.method, "/v1/me/"+route.path, app.requireActivatedUser(app.billing))
		}
		router.HandlerFunc("POST", "/v1/me/checkout", app.requireActivatedUser(app.billing))
		router.HandlerFunc("GET", "/v1/me/subscription", app.requireActivatedUser(app.billing))
	}
	if app.configuration.Features["api-keys"] {
		for _, method := range []string{"GET", "POST"} {
			router.HandlerFunc(method, "/v1/me/keys", app.requirePermission("movies:read", app.keys))
		}
		router.HandlerFunc("PUT", "/v1/me/keys/:id", app.requirePermission("movies:read", app.keys))
		router.HandlerFunc("DELETE", "/v1/me/keys/:id", app.requireActivatedUser(app.keys))
	}
	for _, method := range []string{"GET", "PUT"} {
		router.HandlerFunc(method, "/v1/me/notifications", app.requireActivatedUser(app.notices))
	}
	router.HandlerFunc("POST", "/v1/files", app.requireActivatedUser(app.upload))
	router.HandlerFunc("GET", "/v1/files/:key", app.download)
	router.HandlerFunc("DELETE", "/v1/files/:key", app.requireActivatedUser(app.deleteFile))
	router.HandlerFunc("POST", "/v1/admin/deliveries/:id/retry", app.requirePermission("users:manage", app.retryDelivery))
	router.HandlerFunc("POST", "/v1/admin/jobs/:id/retry", app.requirePermission("users:manage", app.retryJob))
	router.HandlerFunc("POST", "/v1/tokens/oidc", app.federated)
	router.HandlerFunc("GET", "/v1/me/export", app.requireActivatedUser(app.profile))
	router.HandlerFunc("PUT", "/v1/me/settings", app.requireActivatedUser(app.profile))
	for _, method := range []string{"POST", "PUT"} {
		router.HandlerFunc(method, "/v1/me/email", app.requireActivatedUser(app.profile))
	}
	router.HandlerFunc("PUT", "/v1/admin/users/:id/status", app.requirePermission("users:manage", app.status))
	router.HandlerFunc("POST", "/v1/admin/roles", app.requirePermission("users:manage", app.createRole))

	router.NotFound = http.HandlerFunc(app.notFoundResponse)
	router.MethodNotAllowed = http.HandlerFunc(app.methodNotAllowedResponse)

	router.HandlerFunc(http.MethodGet, "/v1/healthcheck", app.healthCheckHandler)

	router.HandlerFunc(http.MethodPost, "/v1/tokens/authentication", app.createAuthenticationTokenHandler)
	router.HandlerFunc(http.MethodPost, "/v1/tokens/password-reset", app.createPasswordResetTokenHandler)
	router.HandlerFunc(http.MethodPost, "/v1/tokens/activation", app.createActivationTokenHandler)

	router.HandlerFunc(http.MethodPost, "/v1/users", app.registerUserHandler)
	router.HandlerFunc(http.MethodPut, "/v1/users/activated", app.activateUserHandler)
	router.HandlerFunc(http.MethodPut, "/v1/users/password", app.updateUserPasswordHandler)

	router.HandlerFunc(http.MethodGet, "/v1/movies", app.requirePermission("movies:read", compress(app.listMoviesHandler)))
	router.HandlerFunc(http.MethodPost, "/v1/movies", app.requirePermission("movies:write", app.createMovieHandler))
	router.HandlerFunc(http.MethodGet, "/v1/movies/:id", app.requirePermission("movies:read", app.showMovieHandler))
	router.HandlerFunc(http.MethodPatch, "/v1/movies/:id", app.requirePermission("movies:write", app.updateMovieHandler))
	router.HandlerFunc(http.MethodDelete, "/v1/movies/:id", app.requirePermission("movies:write", app.deleteMovieHandler))

	router.HandlerFunc("POST", "/v1/tokens/refresh", app.refresh)
	router.HandlerFunc("DELETE", "/v1/tokens/authentication", app.requireAuthenticatedUser(app.revoke))
	router.HandlerFunc("GET", "/v1/me", app.requireActivatedUser(app.currentUserHandler))
	router.HandlerFunc("PATCH", "/v1/me", app.requireActivatedUser(app.rename))
	router.HandlerFunc("DELETE", "/v1/me", app.requireActivatedUser(app.sensitive))
	router.HandlerFunc("PUT", "/v1/me/password", app.requireActivatedUser(app.sensitive))
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		router.HandlerFunc(method, "/v1/me/mfa", app.requireActivatedUser(app.sensitive))
	}
	router.HandlerFunc("GET", "/v1/me/sessions", app.requireActivatedUser(app.sessions))
	router.HandlerFunc("DELETE", "/v1/me/sessions", app.requireActivatedUser(app.revoke))
	router.HandlerFunc("DELETE", "/v1/me/sessions/:id", app.requireActivatedUser(app.revoke))
	router.HandlerFunc("GET", "/v1/admin/users", app.requirePermission("users:manage", app.listUsers))
	router.HandlerFunc("PUT", "/v1/admin/users/:id/role", app.requirePermission("users:manage", app.setRole))

	mux := http.NewServeMux()
	if app.configuration.Features["billing"] && app.configuration.Paddle.Secret != "" {
		mux.Handle("POST /v1/webhooks/paddle", app.recoverPanic(http.HandlerFunc(app.billing)))
	}
	if app.configuration.Environment == "development" {
		docs.Mount(mux)
		mux.HandleFunc("GET /auth/login", app.loginPage)
		mux.HandleFunc("GET /auth/callback", app.loginPage)
	}
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if app.models.DB == nil || app.models.DB.PingContext(ctx) != nil ||
			(app.configuration.Limiter.Enabled && app.cache != nil && app.cache.Ping(ctx).Err() != nil) {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	})
	if secret := app.configuration.MetricsToken; secret != "" {
		mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+secret)) != 1 {
				w.WriteHeader(401)
				return
			}
			app.scrape(w, r)
		})
	}
	mux.Handle("/", app.recoverPanic(
		app.enableCORS(
			app.rateLimit(
				app.authenticate(app.identityLimits(app.audited(app.countRoutes(router)))),
			),
		),
	))
	return mux
}
