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
	// Bound socket I/O even if a peer accepts connections but stops responding.
	opts.ContextTimeoutEnabled = true
	opts.MaxRetries = -1
	if opts.ReadTimeout <= 0 || opts.ReadTimeout > time.Second {
		opts.ReadTimeout = time.Second
	}
	if opts.WriteTimeout <= 0 || opts.WriteTimeout > time.Second {
		opts.WriteTimeout = time.Second
	}
	if opts.DialTimeout <= 0 || opts.DialTimeout > time.Second {
		opts.DialTimeout = time.Second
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
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	n, err := limit.Run(ctx, s, []string{"corego:limit:" + key}, window.Milliseconds()).Int()
	return n <= max, err
}
