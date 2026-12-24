package server

import (
	"api.codepop.co.rs/internal/data"
	"testing"
)

func TestSavedFilters(t *testing.T) {
	a := newReviewOrg(t, "savedviews", 2)
	a.configuration.Features["dashboard"] = true
	a.handler = a.routes()
	const base = "/v1/admin/console/"
	const path = base + "filters"
	a.request("GET", path, "", 403)
	if err := a.models.Permissions.AddForUser(t.Context(), a.u.ID, "users:manage"); err != nil {
		t.Fatal(err)
	}
	a.request("PUT", path, "{}", 422)
	a.request("PUT", path, `{"action":"save","filter":{"label":"X","section":"unknown"}}`, 422)
	a.request("GET", base+"monthly?from=2027-05-02&to=2027-05-01", "", 422)
	a.request("GET", base+"monthly?from=not-a-date", "", 422)
	a.request("GET", base+"monthly?to=2020-05-01", "", 200)
	for range 2 {
		a.request("PUT", path, `{"action":"save","filter":{"label":"Current","section":"subscriptions","state":"active","q":"business","from":"2020-01-01"}}`, 200)
	}
	if n := len(a.request("GET", path, "", 200)["rows"].([]any)); n != 1 {
		t.Fatal(n)
	}
	if rows, e := a.models.Filters(t.Context(), 999999); e != nil || string(rows) != "[]" {
		t.Fatal("wrong scope")
	}
	if n := len(a.request("GET", base+"subscriptions?from=2020-01-01&to=2020-01-01&q="+a.sub, "", 200)["rows"].([]any)); n != 0 {
		t.Fatal(n)
	}
	a.request("PUT", path, `{"action":"remove","filter":{"label":"Current"}}`, 200)
	a.request("PUT", path, `{"action":"remove","filter":{"label":"Current"}}`, 409)
	if err := a.models.SaveFilter(t.Context(), a.u.ID, data.AdminFilter{}, false); err != data.ErrEditConflict {
		t.Fatal(err)
	}
}
