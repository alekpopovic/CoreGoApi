package storage

import (
	"bytes"
	"github.com/minio/minio-go/v7"
	"mime/multipart"
	"net/http"
	"os"
	"testing"
)

func TestMinio(t *testing.T) {
	if os.Getenv("TEST_MINIO") != "1" {
		t.Skip("requires local MinIO")
	}
	addr := os.Getenv("TEST_MINIO_ADDR")
	if addr == "" {
		addr = "127.0.0.1:9000"
	}
	t.Setenv("S3_ENDPOINT", addr)
	t.Setenv("S3_ACCESS_KEY", "minioadmin")
	t.Setenv("S3_SECRET_KEY", "minioadmin")
	t.Setenv("S3_LOCAL_HTTP", "true")
	t.Setenv("S3_BUCKET", "corego-test")
	c, err := client()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err = c.MakeBucket(ctx, "corego-test", minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	if err = Put(ctx, "test", "text/plain", []byte("ok")); err != nil {
		t.Fatal(err)
	}
	u, err := Link(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(u)
	if err != nil {
		t.Fatal("request failed")
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	if err = Delete(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	form, e := Stage(ctx, 1)
	if e != nil {
		t.Fatal(e)
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range form["fields"].(map[string]string) {
		if e = w.WriteField(k, v); e != nil {
			t.Fatal(e)
		}
	}
	part, e := w.CreateFormFile("file", "doc.pdf")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = part.Write([]byte("%PDF-1.7")); e != nil {
		t.Fatal(e)
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	uploaded, e := http.Post(form["url"].(string), w.FormDataContentType(), &buf)
	if e != nil {
		t.Fatal("post failed")
	}
	_ = uploaded.Body.Close()
	if uploaded.StatusCode/100 != 2 {
		t.Fatal(uploaded.StatusCode)
	}
	ticket := form["ticket"].(string)
	if _, e = ReadStage(ctx, 2, ticket); e != ErrStage {
		t.Fatal("cross-account stage", e)
	}
	b, e := ReadStage(ctx, 1, ticket)
	if e != nil || string(b) != "%PDF-1.7" {
		t.Fatal("stage round trip", e)
	}
	if e = DiscardStage(ctx, 1, ticket); e != nil {
		t.Fatal(e)
	}
	if err = c.RemoveBucket(ctx, "corego-test"); err != nil {
		t.Fatal(err)
	}
}
