// Command rotate-key renews one operator-managed credential in a private directory.
package main

import (
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/database"
	"context"
	"crypto/rand"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type rotateFunc func(context.Context, string, string) (bool, error)

func readKey(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 64 {
		return "", os.ErrPermission
	}
	b, err := os.ReadFile(path)
	k := strings.TrimSpace(string(b))
	if err != nil || len(k) != 29 || !strings.HasPrefix(k, "cg_") {
		return "", os.ErrInvalid
	}
	return k, nil
}

func renew(ctx context.Context, path string, rotate rotateFunc) error {
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil || dir.Mode().Perm()&0077 != 0 {
		return os.ErrPermission
	}
	old, err := readKey(path)
	if err != nil {
		return err
	}
	pending := path + ".pending"
	next, err := readKey(pending)
	if errors.Is(err, os.ErrNotExist) {
		next = "cg_" + rand.Text()
		f, e := os.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = f.WriteString(next + "\n")
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	} else if err != nil {
		return err
	}
	ready, err := rotate(ctx, old, next)
	if err != nil {
		return err
	}
	if !ready {
		return os.Remove(pending)
	}
	return os.Rename(pending, path)
}
func run() error {
	c, err := config.Load(nil)
	if err != nil {
		return err
	}
	db, err := database.Open(c)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	path := os.Getenv("COREGO_KEY_FILE")
	if !filepath.IsAbs(path) {
		return os.ErrInvalid
	}
	for {
		if err := renew(context.Background(), path, data.NewModels(db).RotateManagedKey); err != nil {
			return err
		}
		if os.Getenv("COREGO_KEY_WATCH") != "true" {
			return nil
		}
		time.Sleep(12 * time.Hour)
	}
}
func main() {
	if run() != nil {
		log.Fatal("managed key renewal failed")
	}
}
