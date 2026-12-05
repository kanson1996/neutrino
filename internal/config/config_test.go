package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureWithinRoots(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "project")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := EnsureWithinRoots(sub, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if got != sub {
		t.Fatalf("got %q want %q", got, sub)
	}
	outside := t.TempDir()
	if _, err := EnsureWithinRoots(outside, []string{root}); err == nil {
		t.Fatal("outside directory accepted")
	}
	if _, err := EnsureWithinRoots(filepath.Join(root, "nope"), []string{root}); err == nil {
		t.Fatal("missing directory accepted")
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureWithinRoots(file, []string{root}); err == nil {
		t.Fatal("file accepted as directory")
	}
}
