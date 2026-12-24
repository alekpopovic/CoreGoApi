package server

import (
	"fmt"
	"testing"
	"time"
)

func TestOperatorAccountActions(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	const operator = "status-operator@example.org"
	const subject = "status-target@example.org"
	admin := f.register(operator)
	id := f.register(subject)
	if err := f.models.Permissions.AddForUser(ctx, admin, "users:manage"); err != nil {
		t.Fatal(err)
	}
	f.login(operator)
	const roles = "/v1/admin/roles"
	f.request("POST", roles, "{", 400)
	f.request("POST", roles, "{}", 422)
	f.request("POST", roles, `{"name":"demo_reader","permissions":["invalid"]}`, 422)
	const role = `{"name":"demo_reader","permissions":["movies:read"]}`
	f.request("POST", roles, role, 201)
	f.request("POST", roles, role, 409)
	f.request("GET", "/v1/admin/users", "", 200)
	base := fmt.Sprintf("/v1/admin/users/%d/", id)
	f.request("PUT", base+"role", "{", 400)
	f.request("PUT", base+"role", "{}", 422)
	f.request("PUT", base+"role", `{"roles":["invalid"]}`, 422)
	f.request("PUT", base+"role", `{"roles":["demo_reader"]}`, 200)
	f.request("PUT", fmt.Sprintf("/v1/admin/users/%d/status", admin), "{}", 403)
	status := base + "status"
	f.request("PUT", status, "{", 400)
	f.request("PUT", status, "{}", 422)
	f.request("PUT", status, `{"state":"suspended"}`, 422)
	f.request("PUT", status, fmt.Sprintf(`{"state":"suspended","until":%q}`, time.Now().Add(time.Hour).Format(time.RFC3339)), 200)
	f.request("PUT", status, `{"state":"locked"}`, 200)
	f.request("PUT", status, `{"state":"active"}`, 200)
	f.request("PUT", "/v1/admin/users/900000000/status", `{"state":"active"}`, 404)
	user, err := f.models.Users.GetByEmail(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, attempt, e := f.models.ReserveCheckout(ctx, user, "pending", 0)
	if e != nil {
		t.Fatal(e)
	}
	const remove = `{"state":"deleted"}`
	f.request("PUT", status, remove, 409)
	if _, e = f.models.Users.GetByEmail(ctx, subject); e != nil {
		t.Fatal("status was not rolled back", e)
	}
	if e = f.models.ReleaseRejected(ctx, ref, attempt); e != nil {
		t.Fatal(e)
	}
	f.request("PUT", status, remove, 200)
	f.request("PUT", status, `{"state":"active"}`, 200)
}
