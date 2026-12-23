package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerate(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"internal/server", "docs", "migrations"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	spec := filepath.Join(root, "docs/openapi.yaml")
	if err := os.WriteFile(spec, []byte("openapi: 3.0.3\npaths:\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../escape", "type", "files", "main"} {
		if generate(root, name) == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if err := generate(root, "products"); err != nil {
		t.Fatal(err)
	}
	if generate(root, "products") == nil {
		t.Fatal("overwrote existing module")
	}
	for _, file := range []string{"internal/products/repository.go", "internal/server/products_generated.go", "migrations/000001_products.up.sql", "migrations/000001_products.down.sql", "docs/openapi.yaml"} {
		b, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || !strings.Contains(string(b), "products") {
			t.Errorf("%s: invalid output, %v", file, err)
		}
	}
}

func TestRollbackOnCollision(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"internal/server", "docs", "migrations"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"docs/openapi.yaml", "internal/server/books_generated.go"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte("openapi: 3.0.3\npaths:\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if generate(root, "books") == nil {
		t.Fatal("overwrote existing handler")
	}
	if _, err := os.Stat(filepath.Join(root, "internal/books")); !os.IsNotExist(err) {
		t.Fatal("partial module remains")
	}
	if _, err := os.Stat(filepath.Join(root, "internal/server/books_generated.go")); err != nil {
		t.Fatal(err)
	}
}
