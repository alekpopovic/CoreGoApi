package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"api.codepop.co.rs/internal/querypulse"
)

func openDB(conf configuration) (*sql.DB, error) {
	driver, err := querypulse.Register(
		"postgres",
		querypulse.Options{
			OnSuccess: func(ctx context.Context, query string, args []any, duration time.Duration) {
				fmt.Printf("OnSuccess: %v %v %v\n", query, args, duration)
			},
		})
	if err != nil {
		panic(err)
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

	//db.AddQueryHook(dbLogger{})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = db.PingContext(ctx)
	if err != nil {
		return nil, err
	}

	return db, nil
}
