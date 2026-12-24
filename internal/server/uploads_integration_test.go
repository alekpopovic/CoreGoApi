package server

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"api.codepop.co.rs/internal/storage"
)

func TestLocalUploads(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "")
	f := setup(t)
	f.configuration.Features = map[string]bool{"quotas": true}
	f.register("files@example.org")
	f.login("files@example.org")
	const base = "/v1/files"
	f.request("POST", base, "text", 422)
	f.request("POST", base, strings.Repeat("x", 5<<20+1), 422)
	f.configuration.Clamd = "invalid"
	f.request("POST", base, "%PDF-1.5", 503)
	f.configuration.Clamd = ""
	for _, public := range []bool{false, true} {
		path := fmt.Sprintf("%s?temporary=true&public=%t", base, public)
		id := f.request("POST", path, "%PDF-1.5", 201)["id"].(string)
		get := base + "/" + id
		bearer := f.bearer
		f.bearer = ""
		if !public {
			f.request("GET", get, "", 404)
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", get, nil)
		if !public {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		f.handler.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.String() != "%PDF-1.5" || w.Header().Get("Content-Disposition") != "attachment" {
			t.Fatal("download", w.Code)
		}
		f.bearer = bearer
		w = httptest.NewRecorder()
		r = httptest.NewRequest("DELETE", get, nil)
		r.Header.Set("Authorization", "Bearer "+bearer)
		f.handler.ServeHTTP(w, r)
		if w.Code != 204 {
			t.Fatal("delete", w.Code)
		}
		f.request("DELETE", get, "", 404)
		f.request("GET", get, "", 404)
		if err := f.models.DeleteExpiredFile(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestObjectUploads(t *testing.T) {
	addr := os.Getenv("TEST_STORAGE_ADDR")
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Skip("make coverage-full")
	}
	t.Setenv("S3_ENDPOINT", addr)
	t.Setenv("S3_LOCAL_HTTP", "true")
	t.Setenv("S3_BUCKET", "test-uploads")
	t.Setenv("S3_ACCESS_KEY", "test-storage")
	t.Setenv("S3_SECRET_KEY", os.Getenv("TEST_STORAGE_SECRET"))
	for range 2 {
		if e := storage.EnsureBucket(t.Context()); e != nil {
			t.Fatal("bucket setup failed")
		}
	}
	f := setup(t)
	const email = "storage@example.org"
	owner := f.register(email)
	f.login(email)
	const path = "/v1/me/uploads"
	f.request("PUT", path, "{", 400)
	f.request("PUT", path, `{"ticket":"bad"}`, 404)
	form := f.request("POST", path, "", 200)["upload"].(map[string]any)
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for name, v := range form["fields"].(map[string]any) {
		if e := m.WriteField(name, v.(string)); e != nil {
			t.Fatal(e)
		}
	}
	part, e := m.CreateFormFile("file", "demo.pdf")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = io.WriteString(part, "%PDF-1.5"); e != nil {
		t.Fatal(e)
	}
	if e = m.Close(); e != nil {
		t.Fatal(e)
	}
	client := http.Client{Timeout: 5 * time.Second}
	response, e := client.Post(form["url"].(string), m.FormDataContentType(), &b)
	if e != nil {
		t.Fatal("upload failed")
	}
	_ = response.Body.Close()
	if response.StatusCode/100 != 2 {
		t.Fatal("object upload", response.StatusCode)
	}
	ticket := form["ticket"].(string)
	if _, e = storage.ReadStage(t.Context(), owner+1, ticket); e != storage.ErrStage {
		t.Fatal("ticket owner check failed")
	}
	body := fmt.Sprintf(`{"ticket":%q}`, ticket)
	id := f.request("PUT", path, body, 201)["id"].(string)
	f.request("PUT", path, body, 404)
	get := "/v1/files/" + id
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", get, nil)
	r.Header.Set("Authorization", "Bearer "+f.bearer)
	f.handler.ServeHTTP(w, r)
	if w.Code != 302 {
		t.Fatal("expected signed redirect", w.Code)
	}
	response, e = client.Get(w.Header().Get("Location"))
	if e != nil {
		t.Fatal("signed redirect failed")
	}
	result, e := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if e != nil || string(result) != "%PDF-1.5" {
		t.Fatal("object round trip")
	}
	if e = storage.Delete(t.Context(), id); e != nil {
		t.Fatal("delete object")
	}
}

func TestUploadReservation(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	const id = "race-ticket"
	if err := f.models.ReserveObject(ctx, id, 47, true); err != nil {
		t.Fatal(err)
	}
	if f.models.ConsumeStage(ctx, id, 48) == nil {
		t.Fatal("wrong owner")
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- f.models.ConsumeStage(ctx, id, 47) }()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("expected a single winner")
	}
	if _, err := f.models.DB.ExecContext(ctx, "UPDATE upload_reservations SET due=now() WHERE object_id=$1", id); err != nil {
		t.Fatal(err)
	}
	o, err := f.models.ClaimObject(ctx)
	if err != nil || o.ID != id || !o.Staging {
		t.Fatal(err)
	}
	if f.models.ForgetObject(ctx, id, false) == nil {
		t.Fatal("published an abandoned object")
	}
	if err = f.models.ForgetObject(ctx, id, true); err != nil {
		t.Fatal(err)
	}
}
