package server

import (
	"api.codepop.co.rs/internal/cache"
	"api.codepop.co.rs/internal/data"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMovieConditionalRequests(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	const email = "movie-contracts@example.org"
	id := f.register(email)
	if err := f.models.Permissions.AddForUser(ctx, id, "movies:write"); err != nil {
		t.Fatal(err)
	}
	f.login(email)
	const base = "/v1/movies"
	const body = `{"title":"Example film","year":2000,"genres":["drama"]}`
	send := func(method, path, payload, header, value string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(payload))
		r.Header.Set("Authorization", "Bearer "+f.bearer)
		r.Header.Set(header, value)
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(method, path, w.Code, want)
		}
	}
	f.request("POST", base, "{", 400)
	f.request("GET", base+"?cursor=maybe", "", 422)
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		f.request(method, base+"/invalid", "", 404)
	}
	send("POST", base, body, "Idempotency-Key", strings.Repeat("x", 129), 422)
	send("POST", base, body, "Idempotency-Key", "stable", 201)
	send("POST", base, strings.Replace(body, "2000", "2001", 1), "Idempotency-Key", "stable", 409)
	reply := f.request("POST", base, body, 201)
	movie := reply["movie"].(map[string]any)
	key := int64(movie["id"].(float64))
	path := fmt.Sprintf("%s/%d", base, key)
	f.request("PATCH", path, "{", 400)
	f.request("PATCH", path, `{"year":1}`, 422)
	send("PATCH", path, "{}", "If-Match", `"12345"`, 412)
	send("PATCH", path, "{}", "X-Expected-Version", "12345", 409)
	snapshot, e := f.models.Movies.Get(ctx, key)
	if e != nil {
		t.Fatal(e)
	}
	send("PATCH", path, `{"year":2001}`, "If-Match", `"1"`, 200)
	if e = f.models.Movies.Update(ctx, snapshot); !errors.Is(e, data.ErrEditConflict) {
		t.Fatal("lost update", e)
	}
	f.request("DELETE", path, "", 200)
	f.request("DELETE", path, "", 404)
	f.request("PATCH", path, "{}", 404)
}
func TestRedisMovieReads(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("make coverage-full")
	}
	f := setup(t)
	const email = "redis-movies@example.org"
	id := f.register(email)
	if err := f.models.Permissions.AddForUser(t.Context(), id, "movies:write"); err != nil {
		t.Fatal(err)
	}
	f.login(email)
	store, e := cache.Open(url)
	if e != nil {
		t.Fatal("redis not ready")
	}
	defer func() { _ = store.Close() }()
	f.cache = store
	const base = "/v1/movies"
	const path = base + "?title=cachetest"
	for range 2 {
		f.request("GET", path, "", 200)
	}
	film := f.request("POST", base, `{"title":"cachetest","year":2020,"genres":["test"]}`, 201)
	for range 2 {
		if got := len(f.request("GET", path, "", 200)["movies"].([]any)); got != 1 {
			t.Fatal("stale page", got)
		}
	}
	_ = store.Close()
	item := fmt.Sprintf("%s/%.0f", base, film["movie"].(map[string]any)["id"])
	f.request("PATCH", item, `{"year":2021}`, 200)
	f.request("DELETE", item, "", 200)
	if got := len(f.request("GET", path, "", 200)["movies"].([]any)); got != 0 {
		t.Fatal("stale fallback", got)
	}
}
