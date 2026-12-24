package cache

import (
	"api.codepop.co.rs/internal/data"
	"crypto/rand"
	"net"
	"os"
	"testing"
	"time"
)

func TestShared(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("requires redis")
	}
	key := rand.Text()
	for i := range 2 {
		c, err := Open(url)
		if err != nil {
			t.Fatal(err)
		}
		ok, err := c.Allow(t.Context(), key, 1, time.Minute)
		_ = c.Close()
		if err != nil || ok != (i == 0) {
			t.Fatal(ok, err)
		}
	}
}

func TestInvalidation(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("requires redis")
	}
	s, e := Open(url)
	if e != nil {
		t.Fatal(e)
	}
	ctx := t.Context()
	query := rand.Text()
	_, key := s.MoviePage(ctx, query)
	s.SavePage(ctx, key, Page{Movies: []*data.Movie{{ID: 1}}})
	p, _ := s.MoviePage(ctx, query)
	if len(p.Movies) != 1 {
		t.Fatal("miss")
	}
	if e = s.InvalidateMovies(ctx); e != nil {
		t.Fatal(e)
	}
	s.SavePage(ctx, key, p)
	if stale, _ := s.MoviePage(ctx, query); stale.Movies != nil {
		t.Fatal("stale page")
	}
	_ = s.Close()
	if _, k := s.MoviePage(ctx, query); k != "" {
		t.Fatal("cache outage")
	}
}

func TestUnresponsiveCache(t *testing.T) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = l.Close() }()
	start := time.Now()
	if _, err := Open("redis://" + l.Addr().String()); err == nil || time.Since(start) > 4*time.Second {
		t.Fatal("redis handshake did not respect deadline")
	}
}
