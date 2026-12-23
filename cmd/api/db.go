package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	"api.codepop.co.rs/internal/querypulse"
)

func openDB(conf configuration) (*sql.DB, error) {
	driver, err := querypulse.Register(
		"postgres",
		querypulse.Options{
			OnSuccess: func(ctx context.Context, query string, args []any, duration time.Duration) {
				if duration >= 500*time.Millisecond {
					log.Printf("slow SQL operation duration=%s", duration)
				}
			},
		},
	)

	if err != nil {
		return nil, err
	}

	db, err := sql.Open(driver, conf.db.dsn)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(conf.db.maxOpenConns)
	db.SetMaxIdleConns(conf.db.maxIdleConns)

	duration, err := time.ParseDuration(conf.db.maxIdleTime)
	if err != nil {
		return nil, err
	}

	db.SetConnMaxIdleTime(duration)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = db.PingContext(ctx)
	if err != nil {
		return nil, err
	}

	return db, nil
}
