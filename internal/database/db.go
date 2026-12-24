package database

import (
	"context"
	"database/sql"
	"log/slog"
	"sync/atomic"
	"time"

	_ "github.com/lib/pq"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/querypulse"
)

var slowOperations atomic.Uint64

type routeKey struct{}
type routeInfo struct {
	label string
	count *atomic.Uint64
}

// WithRoute accepts a normalized router template, never a raw path or query.
func WithRoute(ctx context.Context, label string, count *atomic.Uint64) context.Context {
	return context.WithValue(ctx, routeKey{}, routeInfo{label, count})
}
func recordSlow(ctx context.Context, duration time.Duration) {
	slowOperations.Add(1)
	route, _ := ctx.Value(routeKey{}).(routeInfo)
	if route.count != nil {
		route.count.Add(1)
	}
	slog.Warn("slow SQL operation", "route", route.label, "duration_ms", duration.Milliseconds())
}

func SlowOperations() uint64 { return slowOperations.Load() }
func Open(conf config.Config) (*sql.DB, error) {
	duration, err := time.ParseDuration(conf.DB.MaxIdleTime)
	if err != nil {
		return nil, err
	}

	driver, err := querypulse.Register(
		"postgres",
		querypulse.Options{
			MinimumDuration: 500 * time.Millisecond,
			OnSuccess: func(ctx context.Context, query string, args []any, duration time.Duration) {
				recordSlow(ctx, duration)
			}, OnError: func(ctx context.Context, _ string, _ []any, duration time.Duration, _ error) {
				if duration >= 500*time.Millisecond {
					recordSlow(ctx, duration)
				}
			},
		},
	)

	if err != nil {
		return nil, err
	}

	db, err := sql.Open(driver, conf.DB.DSN)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(conf.DB.MaxOpenConns)
	db.SetMaxIdleConns(conf.DB.MaxIdleConns)

	db.SetConnMaxIdleTime(duration)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = db.PingContext(ctx)
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}
