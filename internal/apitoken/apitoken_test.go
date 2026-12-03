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

func TestEnsureDoesNotOverwriteConcurrentToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api-token")
	results := make(chan string, 8)
	for i := 0; i < cap(results); i++ {
		go func() {
			token, err := Ensure(path)
			if err != nil {
				token = "error: " + err.Error()
			}
			results <- token
		}()
	}
	first := <-results
	for i := 1; i < cap(results); i++ {
		if got := <-results; got != first {
			t.Fatalf("got %q and %q", first, got)
		}
	}
	if onDisk, err := Read(path); err != nil || onDisk != first {
		t.Fatalf("on disk %q, %v; want %q", onDisk, err, first)
	}
}
