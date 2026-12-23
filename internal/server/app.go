package server

import (
	"api.codepop.co.rs/internal/cache"
	"database/sql"
	"errors"
	"log/slog"
	"os"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/jobs"
)

const (
	version      string     = "0.0.1"
	requestIDKey contextKey = "requestID"
)

type application struct {
	cache         *cache.Store
	configuration config.Config
	logger        *slog.Logger
	models        data.Models
	mailer        jobs.Sender
	metrics       metrics
}

func Run(conf config.Config, db *sql.DB, logger *slog.Logger, mailer jobs.Sender) error {
	app := application{configuration: conf, models: data.NewModels(db), logger: logger, mailer: mailer}
	if url := os.Getenv("REDIS_URL"); url != "" {
		store, err := cache.Open(url)
		if err != nil {
			return errors.New("redis unavailable")
		}
		defer func() { _ = store.Close() }()
		app.cache = store
	}
	return app.serve()
}
