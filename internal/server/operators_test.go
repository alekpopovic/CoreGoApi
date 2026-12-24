package server

import (
	"fmt"
	"testing"
)

func TestOperatorAccess(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"dashboard": true}
	f.handler = f.routes()
	const path = "/v1/admin/console/"
	f.request("GET", path+"monthly", "", 401)
	f.request("GET", path+"growth", "", 401)
	id := f.register("reports-only@example.org")
	f.login("reports-only@example.org")
	for _, tc := range []struct{ code, path string }{{"admin:reports", "monthly"}, {"admin:operations", "performance"}, {"admin:audit", "audit"}} {
		f.request("GET", path+tc.path, "", 403)
		if e := f.models.Permissions.AddForUser(t.Context(), id, tc.code); e != nil {
			t.Fatal(e)
		}
		access := f.request("GET", path+"access", "", 200)
		if access["administrator"] != false || len(access["sections"].([]any)) < 4 {
			t.Fatal("operator scope")
		}
		f.request("GET", path+tc.path, "", 200)
		if tc.code == "admin:reports" {
			if rows := f.request("GET", path+"growth", "", 200)["rows"].([]any); len(rows) != 12 {
				t.Fatal("missing months")
			}
		}
		f.request("GET", path+"users", "", 403)
		f.request("PUT", path+"feature", "{}", 403)
	}
	f.configuration.Environment = "production"
	f.request("GET", path+"monthly", "", 403)
}

func TestAdminInsights(t *testing.T) {
	a := newReviewOrg(t, "insight", 3)
	a.configuration.Features["dashboard"] = true
	a.handler = a.routes()
	const p = "/v1/admin/console/"
	a.request("GET", p+"account?q=1", "", 403)
	if e := a.models.Permissions.AddForUser(t.Context(), a.u.ID, "users:manage"); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"capacity", "account"} {
		a.request("GET", p+key+"?q=invalid", "", 422)
		a.request("GET", p+key+"?q=99999999", "", 404)
	}
	ac := a.request("GET", p+"account?q="+fmt.Sprint(a.u.ID), "", 200)["account"].(map[string]any)
	if ac["activated"] != true || ac["sessions"] == nil || ac["logins"] == nil {
		t.Fatal("account activity")
	}
	details := a.request("GET", p+"capacity?q="+fmt.Sprint(a.org), "", 200)
	if details["usage"].(map[string]any)["seats"] != float64(3) || details["limits"].(map[string]any)["name"] != "business" {
		t.Fatal("capacity")
	}
}
