package apikey

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureCreatesPrivateKeyOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "api-key")

	first, err := Ensure(path)
	if err != nil {
		t.Fatal(err)
	}
	firstKey := string(first)
	if !strings.HasPrefix(firstKey, "sk-") || len(firstKey) != len("sk-")+64 {
		t.Fatalf("unexpected key %q", firstKey)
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
		t.Fatal("Ensure must not replace an existing key")
	}
}

func TestReadMissing(t *testing.T) {
	if _, err := Read(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}
