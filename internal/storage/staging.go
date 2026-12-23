package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/minio/minio-go/v7"
	"io"
	"os"
	"regexp"
	"time"
)

const MaxStaged = 32 << 20

var validTicket = regexp.MustCompile("^[A-Z2-7]{26}$")
var ErrStage = errors.New("missing or invalid staged upload")

func stageKey(owner int64, id string) string { return fmt.Sprintf("staging/%d/%s", owner, id) }

func Stage(ctx context.Context, owner int64) (map[string]any, error) {
	c, e := client()
	if e != nil {
		return nil, e
	}
	policy := minio.NewPostPolicy()
	id := rand.Text()
	for _, e = range []error{policy.SetBucket(os.Getenv("S3_BUCKET")), policy.SetKey(stageKey(owner, id)), policy.SetContentLengthRange(1, MaxStaged), policy.SetExpires(time.Now().Add(5 * time.Minute))} {
		if e != nil {
			return nil, e
		}
	}
	u, fields, e := c.PresignedPostPolicy(ctx, policy)
	if e != nil {
		return nil, e
	}
	return map[string]any{"ticket": id, "url": u.String(), "fields": fields}, nil
}

func ReadStage(ctx context.Context, owner int64, id string) ([]byte, error) {
	if !validTicket.MatchString(id) {
		return nil, ErrStage
	}
	c, e := client()
	if e != nil {
		return nil, e
	}
	o, e := c.GetObject(ctx, os.Getenv("S3_BUCKET"), stageKey(owner, id), minio.GetObjectOptions{})
	if e != nil {
		return nil, e
	}
	defer func() { _ = o.Close() }()
	meta, e := o.Stat()
	if e != nil {
		if minio.ToErrorResponse(e).StatusCode == 404 {
			return nil, ErrStage
		}
		return nil, e
	}
	if meta.Size < 1 || meta.Size > MaxStaged || time.Since(meta.LastModified) > 15*time.Minute {
		return nil, ErrStage
	}
	b := make([]byte, meta.Size)
	if _, e = io.ReadFull(o, b); e != nil {
		return nil, e
	}
	return b, nil
}

func DiscardStage(ctx context.Context, owner int64, id string) error {
	if !validTicket.MatchString(id) {
		return ErrStage
	}
	c, e := client()
	if e != nil {
		return e
	}
	return c.RemoveObject(ctx, os.Getenv("S3_BUCKET"), stageKey(owner, id), minio.RemoveObjectOptions{})
}
