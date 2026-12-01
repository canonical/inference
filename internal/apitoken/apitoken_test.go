package apitoken

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureCreatesPrivateTokenOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "api-token")

	first, err := Ensure(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "sk-") || len(first) != len("sk-")+64 {
		t.Fatalf("unexpected token %q", first)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", info.Mode().Perm())
	}

	second, err := Ensure(path)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatal("Ensure must not replace an existing token")
	}
}

func TestReadMissing(t *testing.T) {
	if _, err := Read(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestFileSourcePicksUpRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api-token")
	source := NewFileSource(path)
	if _, err := source.Token(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}

	first, err := Ensure(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := source.Token()
	if err != nil || got != first {
		t.Fatalf("got %q, %v; want %q", got, err, first)
	}

	rotated, err := Rotate(path)
	if err != nil {
		t.Fatal(err)
	}
	if rotated == first {
		t.Fatal("rotation returned the same token")
	}
	got, err = source.Token()
	if err != nil || got != rotated {
		t.Fatalf("got %q, %v; want %q", got, err, rotated)
	}
}
