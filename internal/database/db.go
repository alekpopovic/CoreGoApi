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
				slowOperations.Add(1)
				slog.Warn("slow SQL operation", "duration_ms", duration.Milliseconds())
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
