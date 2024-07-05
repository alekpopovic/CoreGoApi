package main

import (
	"context"
	"database/sql"
	"time"
)

func openDB(conf configuration) (*sql.DB, error) {

	db, err := sql.Open("postgres", conf.db.dsn)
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
