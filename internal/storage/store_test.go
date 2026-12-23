package storage

import (
	"github.com/minio/minio-go/v7"
	"net/http"
	"os"
	"testing"
)

func TestMinio(t *testing.T) {
	if os.Getenv("TEST_MINIO") != "1" {
		t.Skip("requires local MinIO")
	}
	t.Setenv("S3_ENDPOINT", "127.0.0.1:9000")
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
	if err = c.RemoveBucket(ctx, "corego-test"); err != nil {
		t.Fatal(err)
	}
}
