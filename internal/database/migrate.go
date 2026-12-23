package database

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"

	"api.codepop.co.rs/internal/config"
)

func Migrate(c config.Config, direction string) error {
	path, err := filepath.Abs(filepath.Join(c.Home, "migrations"))
	if err != nil {
		return err
	}
	source := url.URL{Scheme: "file", Path: path}
	m, err := migrate.New(source.String(), c.DB.DSN)
	if err != nil {
		return fmt.Errorf("migration setup failed (%T)", err)
	}
	defer func() { _, _ = m.Close() }()
	switch direction {
	case "up":
		err = m.Up()
	case "down":
		err = m.Steps(-1)
	default:
		return errors.New("expected up or down")
	}
	if errors.Is(err, migrate.ErrNoChange) {
		return nil
	}
	return err
}
