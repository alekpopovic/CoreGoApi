package cache

import (
	"api.codepop.co.rs/internal/data"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/redis/go-redis/v9"
	"time"
)

const generation = "corego:movies:generation"

type Page struct {
	Movies   []*data.Movie `json:"movies"`
	Metadata data.Metadata `json:"metadata"`
}

func (s *Store) MoviePage(ctx context.Context, filters any) (Page, string) {
	var page Page
	if s == nil {
		return page, ""
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	epoch, e := s.Get(ctx, generation).Result()
	if e == redis.Nil {
		if err := s.SetNX(ctx, generation, rand.Text(), time.Hour).Err(); err != nil {
			return page, ""
		}
		epoch, e = s.Get(ctx, generation).Result()
	}
	if e != nil {
		return page, ""
	}
	b, e := json.Marshal(filters)
	if e != nil {
		return page, ""
	}
	key := fmt.Sprintf("corego:movies:%s:%x", epoch, sha256.Sum256(b))
	raw, e := s.Get(ctx, key).Bytes()
	if e != nil || json.Unmarshal(raw, &page) != nil {
		return Page{}, key
	}
	return page, key
}
func (s *Store) SavePage(ctx context.Context, key string, page Page) {
	if key == "" || s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if b, e := json.Marshal(page); e == nil {
		_ = s.Set(ctx, key, b, 30*time.Second).Err()
	}
}
func (s *Store) InvalidateMovies(ctx context.Context) error {
	if s == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	return s.Set(ctx, generation, rand.Text(), time.Hour).Err()
}
