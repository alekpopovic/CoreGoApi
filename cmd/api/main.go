package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/mailer"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/lib/pq"
)

func main() {
	var conf configuration

	flag.IntVar(&conf.port, "port", 4000, "API server port")
	flag.StringVar(&conf.environment, "env", "development", "Environment (development|staging|production)")

	flag.StringVar(&conf.db.dsn, "db-dsn", os.Getenv("GO_API_DB_DSN"), "PostgreSQL DSN")
	flag.IntVar(&conf.db.maxOpenConns, "db-max-open-conns", 25, "PostgreSQL max open connections")
	flag.IntVar(&conf.db.maxIdleConns, "db-max-idle-conns", 25, "PostgreSQL max idle connections")
	flag.StringVar(&conf.db.maxIdleTime, "db-max-idle-time", "15m", "PostgreSQL max connection idle time")

	flag.Float64Var(&conf.limiter.rps, "limiter-rps", 2, "Rate limiter maximum requests per second")
	flag.IntVar(&conf.limiter.burst, "limiter-burst", 4, "Rate limiter maximum burst")
	flag.BoolVar(&conf.limiter.enabled, "limiter-enabled", true, "Enable rate limiter")

	flag.StringVar(&conf.smtp.host, "smtp-host", "localhost", "SMTP host")
	flag.IntVar(&conf.smtp.port, "smtp-port", 1025, "SMTP port")
	flag.StringVar(&conf.smtp.username, "smtp-username", "0abf276416b183", "SMTP username")
	flag.StringVar(&conf.smtp.password, "smtp-password", "d8672aa2264bb5", "SMTP password")
	flag.StringVar(&conf.smtp.sender, "smtp-sender", "Greenlight <no-reply@codepop.co.rs>", "SMTP sender")

	flag.Func("cors-trusted-origins", "Trusted CORS origins (space separated)", func(val string) error {
		conf.cors.trustedOrigins = strings.Fields(val)
		return nil
	})

	flag.Parse()

	logger := log.New(os.Stdout, "", log.Ldate|log.Ltime)

	db, err := openDB(conf)
	if err != nil {
		logger.Fatal(err)
	}

	defer db.Close()

	logger.Printf("database connection pool established")

	migrationDriver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		logger.Fatal(err)
	}

	migrator, err := migrate.NewWithDatabaseInstance(fmt.Sprintf("file:///%s/GoRestAPI/migrations", os.Getenv("HOME")), "postgres", migrationDriver)
	if err != nil {
		logger.Fatal(err)
	}

	err = migrator.Up()
	if err != nil && err != migrate.ErrNoChange {
		logger.Fatal(err)
	}

	logger.Printf("database migrations applied")

	app := &application{
		configuration: conf,
		logger:        logger,
		models:        data.NewModels(db),
		mailer:        mailer.New(conf.smtp.host, conf.smtp.port, conf.smtp.username, conf.smtp.password, conf.smtp.sender),
	}

	err = app.serve()

	logger.Fatal(err)
}
