package server

import (
	"log"
	"sync"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"database/sql"
)

const (
	version      string     = "0.0.1"
	requestIDKey contextKey = "requestID"
)

type application struct {
	configuration config.Config
	logger        *log.Logger
	models        data.Models
	mailer        Sender
	wg            sync.WaitGroup
}

type Sender interface {
	Send(string, string, any) error
}

func Run(conf config.Config, db *sql.DB, logger *log.Logger, mailer Sender) error {
	app := application{configuration: conf, models: data.NewModels(db), logger: logger, mailer: mailer}
	return app.serve()
}
