package server

import (
	"fmt"
	"testing"
)

func TestBulkAccounts(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"dashboard": true}
	f.handler = f.routes()
	id := f.register("bulk-owner@example.org")
	member := f.register("bulk-member@example.org")
	f.login("bulk-member@example.org")
	current := f.bearer
	f.bearer = ""
	f.login("bulk-owner@example.org")
	const path = "/v1/admin/console/bulk"
	f.request("PUT", path, "{}", 403)
	if err := f.models.Permissions.AddForUser(t.Context(), id, "users:manage"); err != nil {
		t.Fatal(err)
	}
	f.request("PUT", path, "{}", 422)
	body := func(a, b int64) string { return fmt.Sprintf(`{"ids":[%d,%d],"action":"lock"}`, a, b) }
	f.request("PUT", path, body(member, id), 403)
	f.request("PUT", path, body(member, member), 409)
	f.request("PUT", path, body(member, 999999999), 409)
	admin := f.bearer
	f.bearer = current
	f.request("GET", "/v1/me", "", 200)
	f.bearer = admin
	for _, action := range []string{"lock", "unlock", "revoke"} {
		f.request("PUT", path, fmt.Sprintf(`{"ids":[%d],"action":%q}`, member, action), 200)
	}
	f.bearer = current
	f.request("GET", "/v1/me", "", 401)
}
