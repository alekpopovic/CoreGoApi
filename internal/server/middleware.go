package server

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/validator"
)

func (app *application) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				w.Header().Set("Connection", "close")
				app.serverErrorResponse(w, r, fmt.Errorf("%s", err))
			}
		}()

		next.ServeHTTP(w, r)
	})
}

func (app *application) enableCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Add("Vary", "Origin")
		if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(app.configuration.Origins, origin) {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Expose-Headers", "ETag, Location, X-Request-Id, X-MFA-Required, Retry-After")
			if r.Method == "OPTIONS" && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE")
				h.Set("Access-Control-Allow-Headers", "Authorization, X-API-Key, X-MFA-Code, Content-Type, X-Expected-Version, If-Match, Idempotency-Key")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (app *application) clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if ip == app.configuration.TrustedProxy {
		if addr := net.ParseIP(r.Header.Get("X-Real-IP")); addr != nil {
			return addr.String()
		}
	}
	return ip
}

func (app *application) rateLimit(next http.Handler) http.Handler {
	cfg := app.configuration.Limiter
	if !cfg.Enabled {
		return next
	}
	type client struct {
		general, auth *rate.Limiter
		lastSeen      time.Time
	}
	var mu sync.Mutex
	clients := map[string]*client{}
	cleanup := time.Now()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := app.clientIP(r)
		mu.Lock()
		now := time.Now()
		if now.Sub(cleanup) > time.Minute {
			for k, c := range clients {
				if now.Sub(c.lastSeen) > 3*time.Minute {
					delete(clients, k)
				}
			}
			cleanup = now
		}
		c := clients[ip]
		if c == nil {
			c = &client{general: rate.NewLimiter(rate.Limit(cfg.RPS), cfg.Burst), auth: rate.NewLimiter(rate.Every(10*time.Second), 5)}
			clients[ip] = c
		}
		c.lastSeen = now
		mu.Unlock()
		sensitive := r.Method != "GET" && (strings.HasPrefix(r.URL.Path, "/v1/tokens/") || strings.HasPrefix(r.URL.Path, "/v1/users") || strings.HasPrefix(r.URL.Path, "/v1/me"))
		if app.cache != nil {
			key, maximum, window := "api:"+ip, cfg.Burst+int(60*cfg.RPS), time.Minute
			if sensitive {
				key = "account:" + ip
				maximum = 6
			}
			ok, err := app.cache.Allow(r.Context(), key, maximum, window)
			if err != nil {
				app.errorResponse(w, r, 503, "rate limiter unavailable")
				return
			}
			if !ok {
				app.rateLimitExceededResponse(w, r)
				return
			}
		}
		if !c.general.Allow() || sensitive && !c.auth.Allow() {
			app.rateLimitExceededResponse(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (app *application) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Authorization")

		authorizationHeader := r.Header.Get("Authorization")
		if key := r.Header.Get("X-API-Key"); key != "" {
			w.Header().Add("Vary", "X-API-Key")
			w.Header().Set("Cache-Control", "private, no-store")
			if !app.configuration.Features["api-keys"] || authorizationHeader != "" || r.Method != "GET" || !movieReadPath.MatchString(r.URL.Path) {
				app.invalidAuthenticationTokenResponse(w, r)
				return
			}
			scope := "details"
			if r.URL.Path == "/v1/movies" {
				scope = "list"
			}
			u, err := app.models.MovieReader(r.Context(), key, scope)
			if errors.Is(err, data.ErrRecordNotFound) {
				app.invalidAuthenticationTokenResponse(w, r)
				return
			}
			if err != nil {
				app.serverErrorResponse(w, r, err)
				return
			}
			next.ServeHTTP(w, app.contextSetUser(r, u))
			return
		}

		if authorizationHeader == "" {
			r = app.contextSetUser(r, data.AnonymousUser)
			next.ServeHTTP(w, r)
			return
		}

		token, ok := strings.CutPrefix(authorizationHeader, "Bearer ")
		if !ok || strings.Contains(token, " ") {
			app.invalidAuthenticationTokenResponse(w, r)
			return
		}

		v := validator.New()

		if data.ValidateTokenPlaintext(v, token); !v.Valid() {
			app.invalidAuthenticationTokenResponse(w, r)
			return
		}

		user, err := app.models.Users.GetForToken(r.Context(), data.ScopeAuthentication, token)
		if err != nil {
			switch {
			case errors.Is(err, data.ErrRecordNotFound):
				app.invalidAuthenticationTokenResponse(w, r)
			default:
				app.serverErrorResponse(w, r, err)
			}
			return
		}

		r = app.contextSetUser(r, user)

		next.ServeHTTP(w, r)
	})
}

func (app *application) requireAuthenticatedUser(next http.HandlerFunc) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := app.contextGetUser(r)

		if user.IsAnonymous() {
			app.authenticationRequiredResponse(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (app *application) requireActivatedUser(next http.HandlerFunc) http.HandlerFunc {
	fn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := app.contextGetUser(r)

		if !user.Activated {
			app.inactiveAccountResponse(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})

	return app.requireAuthenticatedUser(fn)
}

func (app *application) requirePermission(code string, next http.HandlerFunc) http.HandlerFunc {
	fn := func(w http.ResponseWriter, r *http.Request) {
		user := app.contextGetUser(r)

		if (code == "users:manage" || strings.HasPrefix(code, "admin:")) && (app.configuration.Environment == "production" || app.configuration.Environment == "staging") {
			var enabled bool
			if err := app.models.MFAEnabled(r.Context(), user.ID, &enabled); err != nil || !enabled {
				app.notPermittedResponse(w, r)
				return
			}
		}
		if !user.Permissions.Include(code) {
			app.notPermittedResponse(w, r)
			return
		}

		next.ServeHTTP(w, r)
	}

	return app.requireActivatedUser(fn)
}

// Count authenticated identities separately from the pre-authentication IP budget.
func (app *application) identityLimits(next http.Handler) http.Handler {
	cfg := app.configuration.Limiter
	if !cfg.Enabled {
		return next
	}
	type bucket struct {
		limiter *rate.Limiter
		seen    time.Time
	}
	var mu sync.Mutex
	buckets := map[string]*bucket{}
	sweep := time.Now()
	allow := func(r *http.Request, key string, factor int) (bool, error) {
		if app.cache != nil {
			return app.cache.Allow(r.Context(), key, factor*(cfg.Burst+int(60*cfg.RPS)), time.Minute)
		}
		now := time.Now()
		mu.Lock()
		defer mu.Unlock()
		if now.Sub(sweep) > time.Minute {
			for k, b := range buckets {
				if now.Sub(b.seen) > 3*time.Minute {
					delete(buckets, k)
				}
			}
			sweep = now
		}
		b := buckets[key]
		if b == nil {
			b = &bucket{limiter: rate.NewLimiter(rate.Limit(cfg.RPS*float64(factor)), cfg.Burst*factor)}
			buckets[key] = b
		}
		b.seen = now
		return b.limiter.Allow(), nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := app.contextGetUser(r)
		if u.IsAnonymous() {
			next.ServeHTTP(w, r)
			return
		}
		check := func(key string, factor int) bool {
			ok, err := allow(r, key, factor)
			if err != nil {
				app.errorResponse(w, r, 503, "rate limiter unavailable")
				return false
			}
			if !ok {
				app.rateLimitExceededResponse(w, r)
			}
			return ok
		}
		if key := r.Header.Get("X-API-Key"); key != "" && !check(fmt.Sprintf("key:%x", sha256.Sum256([]byte(key))), 1) {
			return
		}
		if !check(fmt.Sprintf("user:%d", u.ID), 2) {
			return
		}
		if tail, found := strings.CutPrefix(r.URL.Path, "/v1/organizations/"); found {
			part, _, _ := strings.Cut(tail, "/")
			if id, e := strconv.ParseInt(part, 10, 64); e == nil && id > 0 {
				var role string
				e = app.models.MemberRole(r.Context(), id, u.ID, &role)
				if e != nil && !errors.Is(e, sql.ErrNoRows) {
					app.serverErrorResponse(w, r, e)
					return
				}
				if e == nil && !check(fmt.Sprintf("org:%d", id), 10) {
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
