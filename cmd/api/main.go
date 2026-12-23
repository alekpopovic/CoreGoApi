package main

import (
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/database"
	"api.codepop.co.rs/internal/mailer"
	"api.codepop.co.rs/internal/server"
	"errors"
	"flag"
	"log"
	"os"
)

func main() {
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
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
	return server.Run(c, db, log.New(os.Stdout, "", log.LstdFlags), mailer.New(m.Host, m.Port, m.Username, m.Password, m.Sender))
}
