package server

import (
	"database/sql"
	"log/slog"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/jobs"
)

const (
	version      string     = "0.0.1"
	requestIDKey contextKey = "requestID"
)

type application struct {
	configuration config.Config
	logger        *slog.Logger
	models        data.Models
	mailer        jobs.Sender
	metrics       metrics
}

func Run(conf config.Config, db *sql.DB, logger *slog.Logger, mailer jobs.Sender) error {
	app := application{configuration: conf, models: data.NewModels(db), logger: logger, mailer: mailer}
	return app.serve()
}
