package storage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNewUsesConfiguredFilePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom.json")
	t.Setenv(filePathEnvVar, path)

	if err := New().AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatalf("AddMissingProviders: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("storage file not written at the configured path: %v", err)
	}
}

func TestStorageGetProvidersReloadsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	c := NewWithPath(path)
	for _, enabled := range []bool{true, false} {
		want := map[string]Provider{"remote": {Enabled: enabled}}
		if err := newDiskFile(path).write(&Document{Providers: want}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := c.GetProviders()
		if err != nil {
			t.Fatalf("GetProviders: %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

func TestStorageMissingFileReturnsEmptyProviders(t *testing.T) {
	c := NewWithPath(filepath.Join(t.TempDir(), "missing.json"))
	providers, err := c.GetProviders()
	if err != nil {
		t.Fatalf("expected no error for missing storage file, got %v", err)
	}
	if providers == nil || len(providers) != 0 {
		t.Fatalf("expected non-nil empty providers, got %v", providers)
	}
}

func TestEnableAndDisableProviderRejectInvalidNames(t *testing.T) {
	c := NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if _, err := c.EnableProvider("../victim"); err == nil {
		t.Fatal("EnableProvider: expected error for invalid name")
	}
	if _, err := c.DisableProvider("../victim"); err == nil {
		t.Fatal("DisableProvider: expected error for invalid name")
	}
}

func TestGetProvidersFailsOnInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := NewWithPath(path)
	if _, err := c.GetProviders(); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestAddMissingProviders(t *testing.T) {
	c := NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if _, err := c.DisableProvider("existing"); err != nil {
		t.Fatal(err)
	}

	if err := c.AddMissingProviders([]string{"existing", "new"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]Provider{"existing": {Enabled: false}, "new": {Enabled: true}}
	got, err := c.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestAddMissingProvidersDoesNotRewriteCompleteStorage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	c := NewWithPath(path)
	if err := c.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := c.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}

	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("storage file was rewritten although no provider was missing")
	}
}

func TestAddMissingProvidersRejectsInvalidNames(t *testing.T) {
	c := NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if err := c.AddMissingProviders([]string{"ok", "../bad"}); err == nil {
		t.Fatal("expected error for invalid name")
	}
	providers, err := c.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 0 {
		t.Fatalf("expected no providers written, got %+v", providers)
	}
}

func TestEnableAndDisableProvider(t *testing.T) {
	c := NewWithPath(filepath.Join(t.TempDir(), "storage.json"))

	for _, step := range []struct {
		enable      bool
		wantChanged bool
	}{
		{enable: true, wantChanged: false},
		{enable: false, wantChanged: true},
		{enable: false, wantChanged: false},
		{enable: true, wantChanged: true},
	} {
		var (
			changed bool
			err     error
		)
		if step.enable {
			changed, err = c.EnableProvider("gemma4")
		} else {
			changed, err = c.DisableProvider("gemma4")
		}
		if err != nil {
			t.Fatal(err)
		}
		if changed != step.wantChanged {
			t.Fatalf("enable=%t changed = %t, want %t", step.enable, changed, step.wantChanged)
		}
		providers, err := c.GetProviders()
		if err != nil {
			t.Fatal(err)
		}
		if providers["gemma4"].Enabled != step.enable {
			t.Fatalf("enabled = %t, want %t", providers["gemma4"].Enabled, step.enable)
		}
	}
}

func TestRemoveProvider(t *testing.T) {
	c := NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if err := c.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveProvider("gemma4"); err != nil {
		t.Fatal(err)
	}
	if exists, err := c.ProviderExists("gemma4"); err != nil || exists {
		t.Fatalf("ProviderExists = %t, %v; want false, nil", exists, err)
	}
	if err := c.RemoveProvider("gemma4"); !errors.Is(err, ErrProviderNotFound) {
		t.Fatalf("got %v, want ErrProviderNotFound", err)
	}
}
