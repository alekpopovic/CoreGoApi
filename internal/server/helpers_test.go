package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func FuzzReadJSON(f *testing.F) {
	for _, s := range []string{"", `{"id":1}`, `{}{}`, `{"name":"test"}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var target struct{ ID int }
		app := application{}
		r := httptest.NewRequest("POST", "/", strings.NewReader(s))
		_ = app.readJSON(httptest.NewRecorder(), r, &target)
	})
}

func BenchmarkHealth(b *testing.B) {
	app := application{}
	r := httptest.NewRequest("GET", "/v1/healthcheck", nil)
	for b.Loop() {
		app.healthCheckHandler(httptest.NewRecorder(), r)
	}
}
