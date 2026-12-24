package server

import (
	"github.com/julienschmidt/httprouter"
	"net/http"
	"slices"
)

var readSections = map[string][]string{
	"admin:reports":    {"monthly", "growth", "recurring", "churn", "revenue"},
	"admin:operations": {"performance", "endpoints", "health", "queue", "deliveries", "webhooks"},
	"admin:audit":      {"audit", "permissions", "errors", "security", "configuration"},
}

// Operators have read-only access to an explicit set of sections. Mutations
// and other sections always use the full administrator permission.
func (a *application) operator(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := "users:manage"
		if r.Method == "GET" {
			section := httprouter.ParamsFromContext(r.Context()).ByName("section")
			grants := a.contextGetUser(r).Permissions
			admin := grants.Include(code)
			var allowed []string
			for permission, sections := range readSections {
				if !admin && grants.Include(permission) && (section == "access" || slices.Contains(sections, section)) {
					code = permission
					allowed = append(allowed, sections...)
				}
			}
			if section == "access" {
				slices.Sort(allowed)
				a.requirePermission(code, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Cache-Control", "no-store")
					a.respond(w, r, 200, envelope{"administrator": admin, "sections": allowed}, nil)
				})(w, r)
				return
			}
		}
		a.requirePermission(code, next)(w, r)
	}
}
