package main

import (
	"errors"
	"flag"
	"log/slog"
	"os"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/database"
	"api.codepop.co.rs/internal/mailer"
	"api.codepop.co.rs/internal/server"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	c, err := config.Load(os.Args[1:])
	if err != nil {
		return err
	}
	if c.AutoMigrate {
		if err := database.Migrate(c, "up"); err != nil {
			return err
		}
	}
	db, err := database.Open(c)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	m := c.SMTP
	return server.Run(c, db, slog.Default(), mailer.New(m.Host, m.Port, m.Username, m.Password, m.Sender, c.Brand))
}
