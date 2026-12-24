package auth

import (
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"api.codepop.co.rs/internal/data"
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
	now := time.Unix(1800000000, 0)
	s := Service{Brand: "Primer", now: func() time.Time { return now }, Models: data.NewModels(db), Key: make([]byte, 32)}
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
	if key.Issuer() != "Primer" {
		t.Fatal("issuer")
	}
	code, err := totp.GenerateCode(key.Secret(), now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetMFA(ctx, u, "invalid", true); !errors.Is(err, ErrInvalid) {
		t.Fatal("malformed code accepted")
	}
	var codes []string
	if err = s.SetMFA(ctx, u, code, true, &codes); err != nil {
		t.Fatal(err)
	}
	u, err = s.Models.Users.GetByEmail(ctx, u.Email)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 8 {
		t.Fatal("missing recovery codes")
	}
	if e := s.Reconfirm(ctx, u, ""); !errors.Is(e, ErrInvalid) {
		t.Fatal("missing step-up accepted", e)
	}
	if e := s.Reconfirm(ctx, u, codes[1]); e != nil {
		t.Fatal(e)
	}
	if e := s.Reconfirm(ctx, u, codes[1]); !errors.Is(e, ErrInvalid) {
		t.Fatal("reused step-up")
	}
	if _, err = s.Login(ctx, u, codes[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Login(ctx, u, codes[0]); !errors.Is(err, ErrInvalid) {
		t.Fatal("used recovery code accepted")
	}
	if err = s.SetMFA(ctx, u, code, true); !errors.Is(err, ErrInvalid) {
		t.Fatal("duplicate activation accepted")
	}
	if err = s.SetMFA(ctx, u, code, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("activation code reused for disabling MFA")
	}
	if _, err = s.Login(ctx, u, code); !errors.Is(err, ErrInvalid) {
		t.Fatalf("code replay: %v", err)
	}
	if _, err = s.Login(ctx, u, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("missing code accepted")
	}
	if _, err = s.Enroll(ctx, u); !errors.Is(err, data.ErrEditConflict) {
		t.Fatal("active MFA overwritten")
	}
	now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(key.Secret(), now)
	if err != nil {
		t.Fatal(err)
	}
	s.Previous = s.Key
	s.Key = make([]byte, 32)
	s.Key[0] = 1
	if _, err = s.Login(ctx, u, code); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(key.Secret(), now)
	if err != nil {
		t.Fatal(err)
	}
	s.Previous = nil
	if err = s.SetMFA(ctx, u, code, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Login(ctx, u, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("stale account version accepted")
	}
	if _, err = db.Exec("DELETE FROM users WHERE id=$1", u.ID); err != nil {
		t.Fatal(err)
	}
}

func TestUnavailableMFAKeys(t *testing.T) {
	ctx := t.Context()
	if _, e := (Service{}).Enroll(ctx, &data.User{}); e == nil {
		t.Fatal("enrollment without key")
	}
	for _, s := range []Service{{}, {Key: make([]byte, 32)}, {Key: make([]byte, 32), Previous: []byte("invalid")}, {Key: make([]byte, 32), Previous: make([]byte, 32)}} {
		if _, e := s.verify(ctx, data.Models{}, 1, nil, ""); e == nil {
			t.Fatal("unreadable MFA data accepted")
		}
	}
}

func TestSessionDeadline(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("make test-integration")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := t.Context()
	s := Service{Key: make([]byte, 32), Models: data.NewModels(db)}
	u := &data.User{Name: "Deadline", Email: "deadline@example.org", Activated: true}
	if err = u.Password.Set("example-password"); err != nil {
		t.Fatal(err)
	}
	if err = s.Models.Users.Insert(ctx, u); err != nil {
		t.Fatal(err)
	}
	pair, err := s.Login(ctx, u, "")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().UTC().Truncate(time.Second).Add(2 * time.Minute)
	if _, err = db.ExecContext(ctx, "UPDATE tokens SET deadline=$1 WHERE session_id=$2", deadline, pair.SessionID); err != nil {
		t.Fatal(err)
	}
	next, err := s.Rotate(ctx, pair.Refresh.Plaintext)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Access.Expiry.Equal(deadline) || !next.Refresh.Expiry.Equal(deadline) {
		t.Fatal("rotation extended session lifetime")
	}
	var bounded bool
	if err = db.QueryRowContext(ctx, "SELECT count(*)=2 AND bool_and(expiry<=deadline) FROM tokens WHERE session_id=$1", next.SessionID).Scan(&bounded); err != nil || !bounded {
		t.Fatal("expiry persisted incorrectly", err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE tokens SET deadline=now()-interval '1 second' WHERE session_id=$1", next.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Rotate(ctx, next.Refresh.Plaintext); !errors.Is(err, ErrInvalid) {
		t.Fatal("expired session renewed", err)
	}
}
func TestEnrollmentRequiresEmail(t *testing.T) {
	if _, err := (Service{Key: make([]byte, 32)}).Enroll(t.Context(), &data.User{}); err == nil {
		t.Fatal("empty enrollment identity")
	}
}
