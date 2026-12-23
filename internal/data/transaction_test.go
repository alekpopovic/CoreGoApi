package data

import (
	"database/sql"
	"errors"
	"os"
	"testing"
)

func TestRollback(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("run scripts/integration.sh")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	m := NewModels(db)
	u := &User{Name: "Rollback", Email: "rollback@example.org"}
	u.Password.hash = []byte("fixture")
	abort := errors.New("rollback")
	err = m.Transaction(t.Context(), func(tx Models) error {
		if err := tx.Users.Insert(t.Context(), u); err != nil {
			return err
		}
		if err := tx.Permissions.AddForUser(t.Context(), u.ID, "movies:read"); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if _, err = m.Users.GetByEmail(t.Context(), u.Email); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("expected rollback, got %v", err)
	}
}
