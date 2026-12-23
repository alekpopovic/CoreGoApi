package auth

import (
	"api.codepop.co.rs/internal/data"
	"database/sql"
	"errors"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"os"
	"testing"
	"time"
)

func TestMFA(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("run make test-integration")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s := Service{Models: data.NewModels(db), Key: make([]byte, 32)}
	u := &data.User{Name: "Test", Email: "mfa@example.org", Activated: true}
	if err := u.Password.Set("test-password"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := s.Models.Users.Insert(ctx, u); err != nil {
		t.Fatal(err)
	}
	uri, err := s.Enroll(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	key, err := otp.NewKeyFromURL(uri)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetMFA(ctx, u, code, true); err != nil {
		t.Fatal(err)
	}
	u, err = s.Models.Users.GetByEmail(ctx, u.Email)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Login(ctx, u, code); !errors.Is(err, ErrInvalid) {
		t.Fatalf("code replay: %v", err)
	}
	if _, err = db.Exec("DELETE FROM users WHERE id=$1", u.ID); err != nil {
		t.Fatal(err)
	}
}
