package server

import (
	"testing"
	"time"
)

func TestCanceledCheckout(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	email := "canceled@example.org"
	f.register(email)
	u, err := f.models.Users.GetByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, attempt, err := f.models.ReserveCheckout(ctx, u, "pri_pro::0", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.models.SaveCheckout(ctx, ref, attempt, "https://example.org/checkout"); err != nil {
		t.Fatal(err)
	}
	cancel := func() {
		if e := f.models.Payment(ctx, ref, attempt, "txn_cancel", "canceled", "USD", "2000", "", time.Now()); e != nil {
			t.Fatal(e)
		}
	}
	cancel()
	_, _, next, err := f.models.ReserveCheckout(ctx, u, "pri_pro::0", 0)
	if err != nil || next == attempt {
		t.Fatal("checkout not released", err)
	}
	cancel()
	if err = f.models.SaveCheckout(ctx, ref, next, "https://example.org/next"); err != nil {
		t.Fatal("late cancellation released newer attempt", err)
	}
}
