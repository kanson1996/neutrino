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

func TestEnsureWithinRootsRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "secret"), 0o755); err != nil {
		t.Fatal(err)
	}
	escape := filepath.Join(root, "escape")
	if err := os.Symlink(outside, escape); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := EnsureWithinRoots(escape, []string{root}); err == nil {
		t.Fatal("symlink pointing outside the root was accepted")
	}

	inside := filepath.Join(root, "project")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(inside, alias); err != nil {
		t.Fatal(err)
	}
	if got, err := EnsureWithinRoots(alias, []string{root}); err != nil || got != alias {
		t.Fatalf("symlink inside root rejected: got %q, err %v", got, err)
	}
}

func TestResolvePathForMissingChild(t *testing.T) {
	root := t.TempDir()
	// EvalSymlinks cannot resolve a not-yet-created child, so the helper must
	// fall back to the nearest existing parent while staying under the root.
	missing := filepath.Join(root, "project", "new", "deeper")
	got, err := resolvePath(missing)
	if err != nil {
		t.Fatal(err)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(realRoot, got); err != nil || rel != filepath.Join("project", "new", "deeper") {
		t.Fatalf("resolvePath(%q) = %q (rel %q, err %v)", missing, got, rel, err)
	}
}
