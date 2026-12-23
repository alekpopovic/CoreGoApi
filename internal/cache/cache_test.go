package cache

import (
	"crypto/rand"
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
