package storage

import (
	"bytes"
	"context"
	"errors"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"os"
	"strings"
	"time"
)

func Configured() bool { return os.Getenv("S3_ENDPOINT") != "" }
func client() (*minio.Client, error) {
	return minio.New(os.Getenv("S3_ENDPOINT"), &minio.Options{Creds: credentials.NewStaticV4(os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY"), ""), Secure: os.Getenv("S3_LOCAL_HTTP") != "true"})
}
func object(id string) string { return "uploads/" + id }
func Put(ctx context.Context, id, mime string, body []byte) error {
	c, err := client()
	if err != nil {
		return err
	}
	_, err = c.PutObject(ctx, os.Getenv("S3_BUCKET"), object(id), bytes.NewReader(body), int64(len(body)), minio.PutObjectOptions{ContentType: mime})
	return err
}
func Link(ctx context.Context, id string) (string, error) {
	if strings.Contains(id, "/") {
		return "", errors.New("invalid id")
	}
	c, err := client()
	if err != nil {
		return "", err
	}
	u, err := c.PresignedGetObject(ctx, os.Getenv("S3_BUCKET"), object(id), 5*time.Minute, nil)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
func Delete(ctx context.Context, id string) error {
	c, err := client()
	if err != nil {
		return err
	}
	return c.RemoveObject(ctx, os.Getenv("S3_BUCKET"), object(id), minio.RemoveObjectOptions{})
}

// EnsureBucket initializes a bucket only when explicitly invoked by setup tools.
func EnsureBucket(ctx context.Context) error {
	c, err := client()
	if err != nil {
		return err
	}
	bucket := os.Getenv("S3_BUCKET")
	exists, err := c.BucketExists(ctx, bucket)
	if err != nil || exists {
		return err
	}
	return c.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
}
