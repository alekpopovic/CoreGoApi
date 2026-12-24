package main

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverPublication(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "key")
	old := "cg_" + rand.Text()
	if e := os.WriteFile(path, []byte(old), 0600); e != nil {
		t.Fatal(e)
	}
	var saved string
	if renew(t.Context(), path, func(_ context.Context, current, next string) (bool, error) {
		saved = next
		return false, context.DeadlineExceeded
	}) == nil {
		t.Fatal("expected interruption")
	}
	if e := renew(t.Context(), path, func(_ context.Context, current, next string) (bool, error) {
		return current == old && next == saved, nil
	}); e != nil {
		t.Fatal(e)
	}
	if v, e := readKey(path); e != nil || v != saved || v == old {
		t.Fatal("publication not recovered")
	}
}
