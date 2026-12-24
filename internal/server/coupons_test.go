package server

import (
	"testing"
)

func TestCouponControls(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"dashboard": true, "billing": true}
	f.configuration.Paddle.Coupon = "DEMO"
	f.configuration.Paddle.Discount = "dsc_original"
	f.handler = f.routes()
	const path = "/v1/admin/console/coupons"
	const email = "coupons@example.org"
	id := f.register(email)
	f.login(email)
	const valid = `{"code":"Demo","discount":"dsc_sandbox","enabled":true}`
	f.request("PUT", path, valid, 403)
	if e := f.models.Permissions.AddForUser(t.Context(), id, "users:manage"); e != nil {
		t.Fatal(e)
	}
	for _, invalid := range []string{`{}`, `{"code":"Demo","discount":"pri_other","enabled":true}`, `{"code":"!!","discount":"dsc_test","enabled":true}`} {
		f.request("PUT", path, invalid, 422)
	}
	f.request("PUT", path, valid, 200)
	if d, ok, e := f.models.Coupon(t.Context(), "demo"); e != nil || !ok || d != "dsc_sandbox" {
		t.Error("mapping failed", e)
	}
	if rows := f.request("GET", path+"?q=emo", "", 200)["rows"].([]any); len(rows) != 1 {
		t.Fatal("coupon missing")
	}
	f.request("PUT", path, `{"code":"demo","discount":"dsc_sandbox","enabled":false}`, 200)
	rows := f.request("GET", "/v1/admin/console/configuration", "", 200)["rows"].([]any)
	if len(rows) < 2 || rows[0].(map[string]any)["actor"] != float64(id) || rows[0].(map[string]any)["previous"] == nil {
		t.Fatal("missing configuration history")
	}
	f.request("POST", "/v1/me/checkout", `{"coupon":"DEMO"}`, 422)
	f.request("POST", "/v1/me/checkout", `{"coupon":"MISSING"}`, 422)
}
