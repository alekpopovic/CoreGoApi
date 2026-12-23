package database

import (
	"api.codepop.co.rs/internal/config"
	"context"
	"database/sql"
	_ "github.com/lib/pq"
	"log/slog"
	"time"

	"api.codepop.co.rs/internal/querypulse"
)

func Open(conf config.Config) (*sql.DB, error) {
	driver, err := querypulse.Register(
		"postgres",
		querypulse.Options{
			OnSuccess: func(ctx context.Context, query string, args []any, duration time.Duration) {
				if duration >= 500*time.Millisecond {
					slog.Warn("slow SQL operation", "duration_ms", duration.Milliseconds())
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

	duration, err := time.ParseDuration(conf.DB.MaxIdleTime)
	if err != nil {
		return nil, err
	}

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
