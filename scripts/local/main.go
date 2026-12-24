// Development helpers are intentionally excluded from the release image.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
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
	if action != "seed" && action != "demo" {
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
	m := data.NewModels(db)
	pass := strings.TrimSpace(string(password))
	if err = seed(ctx, m, pass); err != nil || action == "seed" {
		return err
	}
	if cfg.Features["billing"] {
		return errors.New("disable Paddle to seed synthetic subscriptions")
	}
	n, err := strconv.Atoi(os.Getenv("DEMO_ROWS"))
	if err != nil || n < 1 || n > 1000 {
		return errors.New("invalid row count")
	}
	member, err := m.Users.GetByEmail(ctx, "member@example.invalid")
	if err != nil {
		return err
	}
	if ok, e := member.Password.Matches(pass); e != nil || !ok {
		return errors.New("unexpected member")
	}
	owner := &data.User{Name: "Demo Owner", Email: "owner@example.invalid", Activated: true}
	if old, e := m.Users.GetByEmail(ctx, owner.Email); e == nil {
		ok, e := old.Password.Matches(pass)
		if e != nil || !ok {
			return errors.New("unknown owner")
		}
		return nil
	} else if !errors.Is(e, data.ErrRecordNotFound) {
		return e
	}
	if err = owner.Password.Set(pass); err != nil {
		return err
	}
	return m.Transaction(ctx, func(tx data.Models) error {
		if e := tx.Users.Insert(ctx, owner); e != nil {
			return e
		}
		return tx.DemoWorkspace(ctx, owner.ID, member.ID, n)
	})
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
