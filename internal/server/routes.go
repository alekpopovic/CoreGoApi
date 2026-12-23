package server

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

func (app *application) routes() http.Handler {
	router := httprouter.New()

	router.NotFound = http.HandlerFunc(app.notFoundResponse)
	router.MethodNotAllowed = http.HandlerFunc(app.methodNotAllowedResponse)

	router.HandlerFunc(http.MethodGet, "/v1/healthcheck", app.healthCheckHandler)

	router.HandlerFunc(http.MethodPost, "/v1/tokens/authentication", app.createAuthenticationTokenHandler)
	router.HandlerFunc(http.MethodPost, "/v1/tokens/password-reset", app.createPasswordResetTokenHandler)
	router.HandlerFunc(http.MethodPost, "/v1/tokens/activation", app.createActivationTokenHandler)

	router.HandlerFunc(http.MethodPost, "/v1/users", app.registerUserHandler)
	router.HandlerFunc(http.MethodPut, "/v1/users/activated", app.activateUserHandler)
	router.HandlerFunc(http.MethodPut, "/v1/users/password", app.updateUserPasswordHandler)

	router.HandlerFunc(http.MethodGet, "/v1/movies", app.requirePermission("movies:read", app.listMoviesHandler))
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

	return app.recoverPanic(
		app.enableCORS(
			app.rateLimit(
				app.authenticate(router),
			),
		),
	)
}
