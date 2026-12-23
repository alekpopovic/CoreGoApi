package billing

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"
)

// ReadBreaker is shared by the API and reconciler. Only idempotent reads retry.
type ReadBreaker struct {
	mu       sync.Mutex
	failures int
	until    time.Time
}

func (b *ReadBreaker) allow(now time.Time) bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if now.Before(b.until) {
		return false
	}
	if b.failures >= 5 {
		b.until = now.Add(30 * time.Second)
	}
	return true
}
func (b *ReadBreaker) record(failed bool) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !failed {
		b.failures = 0
		b.until = time.Time{}
		return
	}
	b.failures++
	if b.failures >= 5 {
		b.until = time.Now().Add(30 * time.Second)
	}
}

func (s Service) call(ctx context.Context, method, path string, input, out any) error {
	if method != "GET" {
		return s.once(ctx, method, path, input, out)
	}
	if !s.Breaker.allow(time.Now()) {
		return ErrProvider
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for i := range 3 {
		e := s.once(ctx, method, path, input, out)
		if e != errTransient {
			s.Breaker.record(false)
			return e
		}
		if i == 2 {
			break
		}
		select {
		case <-ctx.Done():
			s.Breaker.record(ctx.Err() == context.DeadlineExceeded)
			return ErrProvider
		case <-time.After(100*time.Millisecond<<i + rand.N(100*time.Millisecond)):
		}
	}
	s.Breaker.record(true)
	return ErrProvider
}
