// Development helpers are intentionally excluded from the release image.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/database"
	"api.codepop.co.rs/internal/storage"
)

func main() {
	if len(os.Args) != 2 || run(os.Args[1]) != nil {
		fmt.Fprintln(os.Stderr, "Local setup failed. Check development configuration and service readiness.")
		os.Exit(1)
	}
}
func run(action string) error {
	cfg, err := config.Load(nil)
	if err != nil {
		return err
	}
	if action == "doctor" {
		fmt.Println("Configuration parsed")
		if !cfg.Features["billing"] {
			fmt.Println("Paddle Sandbox disabled. Offline billing tests remain available.")
		}
		return nil
	}
	if cfg.Environment != "development" || cfg.DB.DSN != "postgres://postgres:postgres@postgres/corego_local?sslmode=disable" {
		return errors.New("expected isolated development database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if action == "bucket" {
		if os.Getenv("S3_ENDPOINT") != "objects.localhost:9000" || os.Getenv("S3_BUCKET") != "corego-local" {
			return errors.New("expected local bucket")
		}
		return storage.EnsureBucket(ctx)
	}
	if action != "seed" {
		return errors.New("unknown action")
	}
	password, err := io.ReadAll(io.LimitReader(os.Stdin, 73))
	if err != nil || len(password) < 25 || len(password) > 72 {
		return errors.New("missing local fixture secret")
	}
	db, err := database.Open(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	return seed(ctx, data.NewModels(db), strings.TrimSpace(string(password)))
}

func seed(ctx context.Context, m data.Models, password string) error {
	admin := &data.User{Name: "Local Admin", Email: "admin@example.invalid", Activated: true}
	member := &data.User{Name: "Local Member", Email: "member@example.invalid", Activated: true}
	if e := admin.Password.Set(password); e != nil {
		return e
	}
	if e := member.Password.Set(password); e != nil {
		return e
	}
	return m.Transaction(ctx, func(tx data.Models) error {
		if existing, err := tx.Users.GetByEmail(ctx, admin.Email); err == nil {
			ok, err := existing.Password.Matches(password)
			if err != nil || !ok {
				return errors.New("existing account is not a local fixture")
			}
			return nil
		} else if !errors.Is(err, data.ErrRecordNotFound) {
			return err
		}
		for _, user := range []*data.User{admin, member} {
			if e := tx.Users.Insert(ctx, user); e != nil {
				return e
			}
			permissions := []string{"movies:read"}
			if user == admin {
				permissions = append(permissions, "movies:write", "users:manage")
			}
			if e := tx.Permissions.AddForUser(ctx, user.ID, permissions...); e != nil {
				return e
			}
		}
		var org int64
		if e := tx.CreateOrganization(ctx, "Demo Studio", admin.ID, &org); e != nil {
			return e
		}
		if e := tx.AddOwner(ctx, org, admin.ID); e != nil {
			return e
		}
		return tx.AddMember(ctx, org, member.ID, "reader")
	})
}
