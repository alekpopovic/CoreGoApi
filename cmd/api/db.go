package main

import (
	"context"
	"database/sql"
	"time"
)

//type dbLogger struct{}

//func (d dbLogger) BeforeQuery(c context.Context, q *pg.QueryEvent) (context.Context, error) {
//	return c, nil
//}

//func (d dbLogger) AfterQuery(c context.Context, q *pg.QueryEvent) error {
//	fmt.Println(q.FormattedQuery())
//	return nil
//}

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

	//db.AddQueryHook(dbLogger{})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = db.PingContext(ctx)
	if err != nil {
		return nil, err
	}

	return db, nil
}
