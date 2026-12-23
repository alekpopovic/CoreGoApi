package cache

import (
	"context"
	"github.com/redis/go-redis/v9"
	"time"
)

type Store struct{ *redis.Client }

func Open(url string) (*Store, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	c := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = c.Ping(ctx).Err(); err != nil {
		_ = c.Close()
		return nil, err
	}
	return &Store{c}, nil
}

var limit = redis.NewScript(`
local n=redis.call('INCR',KEYS[1])
if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end
return n
`)

func (s *Store) Allow(ctx context.Context, key string, max int, window time.Duration) (bool, error) {
	n, err := limit.Run(ctx, s, []string{"corego:limit:" + key}, window.Milliseconds()).Int()
	return n <= max, err
}
