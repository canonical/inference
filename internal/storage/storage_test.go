package storage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func newTestStorage(t *testing.T) (Storage, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "storage.json")
	return NewWithPath(path), path
}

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

func TestGetProvidersReloadsFile(t *testing.T) {
	s, path := newTestStorage(t)
	for _, enabled := range []bool{true, false} {
		want := map[string]Provider{"remote": {Enabled: enabled}}
		if err := newFileStorage(path).write(&Document{Providers: want}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := s.GetProviders()
		if err != nil {
			t.Fatalf("GetProviders: %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

func TestGetProvidersWithoutFileIsEmpty(t *testing.T) {
	s, _ := newTestStorage(t)
	providers, err := s.GetProviders()
	if err != nil {
		t.Fatalf("expected no error for missing storage file, got %v", err)
	}
	if providers == nil || len(providers) != 0 {
		t.Fatalf("expected non-nil empty providers, got %v", providers)
	}
}

func TestStorageFailsOnUnreadableFile(t *testing.T) {
	s, path := newTestStorage(t)
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, call := range map[string]func() error{
		"GetProviders":        func() error { _, err := s.GetProviders(); return err },
		"ProviderExists":      func() error { _, err := s.ProviderExists("gemma4"); return err },
		"AddMissingProviders": func() error { return s.AddMissingProviders([]string{"gemma4"}) },
		"EnableProvider":      func() error { _, err := s.EnableProvider("gemma4"); return err },
		"DisableProvider":     func() error { _, err := s.DisableProvider("gemma4"); return err },
		"RemoveProvider":      func() error { return s.RemoveProvider("gemma4") },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: expected error for invalid JSON", name)
		}
	}
}

func TestStorageFailsWhenFileCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	s, path := newTestStorage(t)
	if err := s.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	for name, call := range map[string]func() error{
		"AddMissingProviders": func() error { return s.AddMissingProviders([]string{"qwen3"}) },
		"DisableProvider":     func() error { _, err := s.DisableProvider("gemma4"); return err },
		"RemoveProvider":      func() error { return s.RemoveProvider("gemma4") },
	} {
		if err := call(); !errors.Is(err, os.ErrPermission) {
			t.Errorf("%s: error = %v, want permission error", name, err)
		}
	}
}

func TestEnableAndDisableProviderRejectInvalidNames(t *testing.T) {
	s, path := newTestStorage(t)
	if _, err := s.EnableProvider("../victim"); err == nil {
		t.Fatal("EnableProvider: expected error for invalid name")
	}
	if _, err := s.DisableProvider("../victim"); err == nil {
		t.Fatal("DisableProvider: expected error for invalid name")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("storage file should not be written, stat error = %v", err)
	}
}

func TestAddMissingProviders(t *testing.T) {
	s, _ := newTestStorage(t)
	if _, err := s.DisableProvider("existing"); err != nil {
		t.Fatal(err)
	}

	if err := s.AddMissingProviders([]string{"existing", "new"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]Provider{"existing": {Enabled: false}, "new": {Enabled: true}}
	got, err := s.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestAddMissingProvidersDoesNotRewriteCompleteStorage(t *testing.T) {
	s, path := newTestStorage(t)
	if err := s.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.AddMissingProviders([]string{"gemma4"}); err != nil {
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
	s, path := newTestStorage(t)
	if err := s.AddMissingProviders([]string{"ok", "../bad"}); err == nil {
		t.Fatal("expected error for invalid name")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("storage file should not be written, stat error = %v", err)
	}
}

func TestEnableAndDisableProvider(t *testing.T) {
	s, _ := newTestStorage(t)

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
			changed, err = s.EnableProvider("gemma4")
		} else {
			changed, err = s.DisableProvider("gemma4")
		}
		if err != nil {
			t.Fatal(err)
		}
		if changed != step.wantChanged {
			t.Fatalf("enable=%t changed = %t, want %t", step.enable, changed, step.wantChanged)
		}
		providers, err := s.GetProviders()
		if err != nil {
			t.Fatal(err)
		}
		if providers["gemma4"].Enabled != step.enable {
			t.Fatalf("enabled = %t, want %t", providers["gemma4"].Enabled, step.enable)
		}
	}
}

func TestRemoveProvider(t *testing.T) {
	s, _ := newTestStorage(t)
	if err := s.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveProvider("gemma4"); err != nil {
		t.Fatal(err)
	}
	if exists, err := s.ProviderExists("gemma4"); err != nil || exists {
		t.Fatalf("ProviderExists = %t, %v; want false, nil", exists, err)
	}
	if err := s.RemoveProvider("gemma4"); !errors.Is(err, ErrProviderNotFound) {
		t.Fatalf("got %v, want ErrProviderNotFound", err)
	}
}
