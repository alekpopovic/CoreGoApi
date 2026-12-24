package server

import (
	"api.codepop.co.rs/internal/data"
	"testing"
)

func TestLocalDemo(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	owner := f.register("demo-owner@example.org")
	member := f.register("demo-member@example.org")
	err := f.models.Transaction(ctx, func(tx data.Models) error { return tx.DemoWorkspace(ctx, owner, member, 3) })
	if err != nil {
		t.Fatal(err)
	}
	f.configuration.DemoBilling = true
	f.configuration.Environment = "development"
	f.handler = f.routes()
	f.login("demo-owner@example.org")
	if f.request("GET", "/v1/me/subscription", "", 200)["subscription"].(map[string]any)["tier"] != "pro" {
		t.Fatal("plan")
	}
	if len(f.request("GET", "/v1/me/payments", "", 200)["payments"].([]any)) != 6 {
		t.Fatal("payments")
	}
	f.request("POST", "/v1/me/checkout", "{}", 404)
	f.request("PUT", "/v1/me/subscription", "{}", 405)
	f.configuration.Environment = "production"
	f.handler = f.routes()
	f.request("GET", "/v1/me/subscription", "", 404)
}
