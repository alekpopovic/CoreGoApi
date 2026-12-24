package server

import (
	"github.com/julienschmidt/httprouter"
	"net/http"
)

// Operators have read-only access to an explicit set of sections. Mutations
// and other sections always use the full administrator permission.
func (a *application) operator(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := "users:manage"
		if r.Method == "GET" && !a.contextGetUser(r).Permissions.Include(code) {
			switch httprouter.ParamsFromContext(r.Context()).ByName("section") {
			case "monthly", "recurring", "churn", "revenue":
				code = "admin:reports"
			case "performance", "endpoints", "health", "queue", "deliveries", "webhooks":
				code = "admin:operations"
			case "audit", "permissions", "errors", "security", "configuration":
				code = "admin:audit"
			}
		}
		a.requirePermission(code, next)(w, r)
	}
}
