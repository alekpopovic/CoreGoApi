package data

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAbortedWrites(t *testing.T) {
	m := consistencyModels(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, err := range map[string]error{
		"consume":          m.ConsumeStage(ctx, "aborted", 1),
		"forget":           m.ForgetObject(ctx, "aborted", false),
		"automatic":        m.ChangeOptions(ctx, 1, 23, new(bool)),
		"cancel schedule":  m.ChangeOptions(ctx, 1, 23, nil),
		"reject":           m.RejectChange(ctx, PlanChange{}),
		"demo":             m.DemoWorkspace(ctx, 1, 2, 3),
		"claim membership": m.MemberCapacity(ctx, 1, true),
		"release":          m.CanRelease(ctx, 1),
		"remove":           m.RemoveMember(ctx, 1, "2"),
		"refund":           m.RejectAdjustment(ctx, "missing"),
		"permission":       m.Permissions.AddForUser(ctx, 1, "users:manage"),
	} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %T", name, err)
		}
	}
}
func TestAccountWriteGuards(t *testing.T) {
	m := consistencyModels(t)
	ctx := t.Context()
	account := User{ID: 90000009, Version: 1}
	for _, e := range []error{
		m.BulkAccounts(ctx, 1, nil, "revoke"),
		m.BulkAccounts(ctx, 1, []int64{account.ID}, "delete"),
		m.ReserveAdjustment(ctx, "txn_missing", 1, "ref", "", 0, ""),
		m.StoreUpload(ctx, &account, 12, false, "never_reserved", "image/png", false, true, nil, nil),
		m.ChangeOptions(ctx, account.ID, 12, new(bool)),
	} {
		if e != ErrEditConflict {
			t.Fatalf("expected conflict, got %v", e)
		}
	}
	if err := m.ReplaceRoles(ctx, 1, account.ID, []string{"reader"}); err != ErrRecordNotFound {
		t.Fatal(err)
	}
	if e := m.Schedule(ctx, account.ID, 901, PlanChange{Plan: "business"}, time.Now()); e != ErrRecordNotFound {
		t.Fatal(e)
	}
	if e := m.StoreUpload(ctx, &account, 12, true, "missing", "image/png", false, true, nil, nil); e != ErrEditConflict {
		t.Fatal(e)
	}
	if _, _, e := m.OrganizationUsage(ctx, account.ID, 901); e != ErrRecordNotFound {
		t.Fatal(e)
	}
}
func TestAbortedDemoRollsBack(t *testing.T) {
	m := consistencyModels(t)
	ctx := t.Context()
	u := User{Name: "Rollback", Email: "demo-rollback@example.org", Activated: true}
	u.Password.hash = []byte("local")
	err := m.Transaction(ctx, func(tx Models) error {
		if e := tx.Users.Insert(ctx, &u); e != nil {
			return e
		}
		return tx.DemoWorkspace(ctx, u.ID, 999999999, 5)
	})
	if err == nil || u.ID < 1 {
		t.Fatal("expected missing member to abort the transaction")
	}
	if _, e := m.Users.GetByEmail(ctx, u.Email); e != ErrRecordNotFound {
		t.Fatal("partial demo", e)
	}
}
