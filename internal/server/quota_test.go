package server

import (
	"api.codepop.co.rs/internal/organizations"
	"errors"
	"testing"
)

func TestConcurrentQuotas(t *testing.T) {
	f := setup(t)
	f.configuration.Features = map[string]bool{"quotas": true}
	f.register("limits@example.org")
	f.login("limits@example.org")
	f.request("GET", "/v1/me/usage", "", 200)
	u, err := f.models.Users.GetByEmail(t.Context(), "limits@example.org")
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 6)
	for range 6 {
		go func() {
			_, e := organizations.Execute(t.Context(), f.models, u, 0, "create", "", organizations.Input{Name: "Workspace"}, true)
			results <- e
		}()
	}
	created := 0
	for range 6 {
		e := <-results
		if e == nil {
			created++
		} else if !errors.Is(e, organizations.ErrQuota) {
			t.Error(e)
		}
	}
	if created != 3 {
		t.Fatalf("created %d", created)
	}
	f.request("POST", "/v1/organizations", `{"name":"Extra"}`, 409)
}
