package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureAPIKeyCreatesPrivateKeyOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "api-key.txt")

	first, err := ensureAPIKey(path, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "sk-") || len(first) != len("sk-")+64 {
		t.Fatalf("unexpected key %q", first)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", info.Mode().Perm())
	}

	second, err := ensureAPIKey(path, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatal("ensureAPIKey must not replace an existing key")
	}
}

func TestReadAPIKeyMissing(t *testing.T) {
	if _, err := readAPIKey(filepath.Join(t.TempDir(), "missing"), slog.Default()); !errors.Is(err, errAPIKeyNotFound) {
		t.Fatalf("got %v, want %v", err, errAPIKeyNotFound)
	}
}

func TestReadAPIKeyPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api-key.txt")
	if err := os.WriteFile(path, []byte("existing-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		mode fs.FileMode
		warn bool
	}{
		{mode: 0o600},
		{mode: 0o400},
		{mode: 0o644, warn: true},
		{mode: 0o440, warn: true},
	} {
		t.Run(fmt.Sprintf("%04o", tt.mode), func(t *testing.T) {
			if err := os.Chmod(path, tt.mode); err != nil {
				t.Fatal(err)
			}
			var logs strings.Builder
			logger := slog.New(slog.NewTextHandler(&logs, nil))

			key, err := readAPIKey(path, logger)
			if err != nil {
				t.Fatal(err)
			}
			if key != "existing-key" {
				t.Fatalf("got key %q, want existing-key", key)
			}
			output := logs.String()
			if !tt.warn {
				if output != "" {
					t.Errorf("unexpected log: %q", output)
				}
				return
			}
			for _, want := range []string{"level=WARN", "API key file permissions are too permissive", path, fmt.Sprintf(" mode=%04o ", tt.mode), "recommended-mode=0600"} {
				if !strings.Contains(output, want) {
					t.Errorf("log %q does not contain %q", output, want)
				}
			}
		})
	}
}
