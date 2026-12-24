package data

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func consistencyModels(t *testing.T) Models {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("make test-integration")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewModels(db)
}

func TestAccountWriteConflicts(t *testing.T) {
	m := consistencyModels(t)
	ctx := t.Context()
	first := User{Name: "First", Email: "conflict-1@example.org", Activated: true}
	if e := first.Password.Set(strings.Repeat("x", 73)); e == nil {
		t.Fatal("oversized password accepted")
	}
	if _, e := first.Password.Matches("anything"); e == nil {
		t.Fatal("missing hash treated as valid")
	}
	if e := first.Password.Set("test-password"); e != nil {
		t.Fatal(e)
	}
	second := first
	if e := m.Users.Insert(ctx, &first); e != nil {
		t.Fatal(e)
	}
	if e := m.Users.Insert(ctx, &second); !errors.Is(e, ErrDuplicateEmail) {
		t.Fatal("duplicate registration", e)
	}
	second.Email = "conflict-2@example.org"
	if e := m.Users.Insert(ctx, &second); e != nil {
		t.Fatal(e)
	}
	duplicate := first
	duplicate.Email = strings.ToUpper(second.Email)
	if e := m.Users.Update(ctx, &duplicate); !errors.Is(e, ErrDuplicateEmail) {
		t.Fatal("duplicate email update", e)
	}
	code, e := m.Users.ChangeCode(ctx, first.ID, second.Email)
	if e != nil {
		t.Fatal(e)
	}
	changed := first
	if e = m.ConfirmEmail(ctx, &changed, code); !errors.Is(e, ErrEditConflict) {
		t.Fatal("collision", e)
	}
	stale := first
	first.Name = "Changed"
	if e = m.Users.Update(ctx, &first); e != nil {
		t.Fatal(e)
	}
	for _, action := range []func() error{
		func() error { return m.Users.Update(ctx, &stale) },
		func() error { return m.DeleteAccount(ctx, &stale) },
		func() error { return m.QueueEmail(ctx, &stale, "stale@example.org") },
		func() error { return m.ConfirmEmail(ctx, &stale, code) },
		func() error { _, _, _, e := m.ReserveCheckout(ctx, &stale, "checkout", 0); return e },
	} {
		if e := action(); !errors.Is(e, ErrEditConflict) {
			t.Fatal("stale write accepted", e)
		}
	}
	if _, _, _, e := m.ReserveCheckout(ctx, &first, "attempt", 987654321); !errors.Is(e, ErrRecordNotFound) {
		t.Fatal("foreign checkout", e)
	}
	if _, _, e := m.BillableMembers(ctx, first.ID, 987654321, "business"); !errors.Is(e, ErrRecordNotFound) {
		t.Fatal("unknown team", e)
	}
	if e = m.SecurityNotice(ctx, first.ID, "unknown"); !errors.Is(e, ErrRecordNotFound) {
		t.Fatal("unknown notice", e)
	}
	if e = m.Users.Lock(ctx, &User{ID: 987654321}); !errors.Is(e, ErrEditConflict) {
		t.Fatal("missing account", e)
	}
	if e = m.DeleteAccount(ctx, &second); e != nil {
		t.Fatal(e)
	}
	if e = m.DeleteAccount(ctx, &first); e != nil {
		t.Fatal(e)
	}
}
func TestCanceledModelOperations(t *testing.T) {
	m := consistencyModels(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	expectCanceled := func(e error) {
		t.Helper()
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("cancellation lost, got %T", e)
		}
	}
	u := &User{ID: 90000000, Name: "Canceled", Email: "canceled-model@example.org"}
	expectCanceled(m.Users.Insert(ctx, u))
	expectCanceled(m.Users.Update(ctx, u))
	_, e := m.Users.GetByEmail(ctx, u.Email)
	expectCanceled(e)
	_, e = m.Users.GetForToken(ctx, ScopeAuthentication, "fixture")
	expectCanceled(e)
	_, e = m.ListUsers(ctx, 0)
	expectCanceled(e)
	_, e = m.Tokens.Sessions(ctx, u.ID)
	expectCanceled(e)
	expectCanceled(m.Tokens.Revoke(ctx, u.ID, 1))
	_, e = m.Tokens.Issue(ctx, u.ID)
	expectCanceled(e)
	expectCanceled(m.SaveCheckout(ctx, "fixture", "fixture", ""))
	movie := &Movie{ID: 90000000, Title: "Canceled", Year: 2020, Genres: []string{"drama"}}
	_, e = m.Movies.Get(ctx, movie.ID)
	expectCanceled(e)
	expectCanceled(m.Movies.Update(ctx, movie))
	expectCanceled(m.Movies.Delete(ctx, movie.ID))
	_, _, e = m.Movies.GetAll(ctx, "", []string{}, Filters{Sort: "id", SortSafelist: []string{"id"}, Page: 1, PageSize: 20})
	expectCanceled(e)
	if _, e = m.Movies.Get(t.Context(), 0); !errors.Is(e, ErrRecordNotFound) {
		t.Error("invalid movie id", e)
	}
	if e = m.Movies.Delete(t.Context(), 0); !errors.Is(e, ErrRecordNotFound) {
		t.Error("invalid delete id", e)
	}
	if e = m.ApplySubscription(t.Context(), "unassociated", "sub_orphan", "evt_orphan", "active", "", "", nil, time.Now(), Pricing{}); e != nil {
		t.Fatal(e)
	}
}
