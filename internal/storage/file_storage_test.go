package storage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

func newTestStorage(t *testing.T) (Storage, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "storage.json")
	return NewWithPath(path), path
}

func TestNewUsesConfiguredFilePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom.json")
	t.Setenv(filePathEnvVar, path)

	if err := New().UpsertProviders([]PartialProvider{{Name: "gemma4"}}); err != nil {
		t.Fatalf("UpsertProviders: %v", err)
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
		"GetProviders":   func() error { _, err := s.GetProviders(); return err },
		"ProviderExists": func() error { _, err := s.ProviderExists("gemma4"); return err },
		"UpsertProviders": func() error {
			return s.UpsertProviders([]PartialProvider{{Name: "gemma4"}})
		},
		"EnableProvider":  func() error { _, err := s.EnableProvider("gemma4"); return err },
		"DisableProvider": func() error { _, err := s.DisableProvider("gemma4"); return err },
		"RemoveProvider":  func() error { return s.RemoveProvider("gemma4") },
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
	if err := s.UpsertProviders([]PartialProvider{{Name: "gemma4"}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	for name, call := range map[string]func() error{
		"UpsertProviders": func() error {
			return s.UpsertProviders([]PartialProvider{{Name: "qwen3"}})
		},
		"DisableProvider": func() error { _, err := s.DisableProvider("gemma4"); return err },
		"RemoveProvider":  func() error { return s.RemoveProvider("gemma4") },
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

func TestUpsertProviders(t *testing.T) {
	s, _ := newTestStorage(t)
	if _, err := s.DisableProvider("existing"); err != nil {
		t.Fatal(err)
	}

	if err := s.UpsertProviders([]PartialProvider{{Name: "existing"}, {Name: "new"}}); err != nil {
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

func TestUpsertProvidersDoesNotRewriteCompleteStorage(t *testing.T) {
	s, path := newTestStorage(t)
	if err := s.UpsertProviders([]PartialProvider{{Name: "gemma4"}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.UpsertProviders([]PartialProvider{{Name: "gemma4"}}); err != nil {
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

func TestUpsertProvidersRejectsInvalidNames(t *testing.T) {
	s, path := newTestStorage(t)
	if err := s.UpsertProviders([]PartialProvider{{Name: "ok"}, {Name: "../bad"}}); err == nil {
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
	if err := s.UpsertProviders([]PartialProvider{{Name: "gemma4"}}); err != nil {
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

func TestFilePath(t *testing.T) {
	snapData := t.TempDir()
	customPath := filepath.Join(t.TempDir(), "custom.json")
	t.Setenv("SNAP_DATA", snapData)

	for _, tt := range []struct {
		name string
		path string
		want string
	}{
		{name: "default", want: filepath.Join(snapData, "storage.json")},
		{name: "custom", path: customPath, want: customPath},
		{name: "expanded custom", path: "$SNAP_DATA/custom.json", want: filepath.Join(snapData, "custom.json")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(filePathEnvVar, tt.path)
			if got := getStorageFilePath(); got != tt.want {
				t.Fatalf("filePath() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWriteThenReadRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	want := &Document{
		Providers: map[string]Provider{
			"local":  {Enabled: true},
			"remote": {Enabled: false},
		},
	}

	f := newFileStorage(path)
	if err := f.write(want); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := f.read()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestWriteReplacesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFileStorage(path)
	if err := f.write(&Document{Providers: map[string]Provider{"a": {Enabled: true}}}); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := f.read()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.Providers["a"].Enabled {
		t.Fatalf("got %+v, want provider a enabled", got.Providers)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected only the storage file, found %d entries", len(entries))
	}
}

func TestWriteCleansUpTemporaryFileOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := newFileStorage(path).write(&Document{}); err == nil {
		t.Fatal("expected error when replacing a directory")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "storage.json" || !entries[0].IsDir() {
		t.Fatalf("expected only the original directory, got %v", entries)
	}
}

func TestReadLockedReleasesLockOnReadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := newFileStorage(path).readLocked(); err == nil {
		t.Fatal("expected error for invalid JSON")
	}

	lockFile, err := os.OpenFile(path+".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lockFile.Close(); err != nil {
			t.Errorf("closing lock file: %v", err)
		}
	})
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("lock was not released after read error: %v", err)
	}
}

func TestReadMissingFileReturnsEmptyDocument(t *testing.T) {
	doc, err := newFileStorage(filepath.Join(t.TempDir(), "missing.json")).read()
	if err != nil {
		t.Fatal(err)
	}
	if doc.Providers == nil || len(doc.Providers) != 0 {
		t.Fatalf("got %+v, want non-nil empty providers", doc.Providers)
	}
}

func TestReadInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newFileStorage(path).read(); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestReadUnreadableFile(t *testing.T) {
	if _, err := newFileStorage(t.TempDir()).read(); err == nil {
		t.Fatal("expected error when reading a directory")
	}
}

func TestReadAndWriteExpandEnvironment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SNAP_DATA", dir)
	f := newFileStorage("$SNAP_DATA/storage.json")
	want := &Document{Providers: map[string]Provider{"gemma4": {Enabled: true}}}
	if err := f.write(want); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "storage.json")); err != nil {
		t.Fatalf("storage file not written at expanded path: %v", err)
	}
	got, err := f.read()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestWriteFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := newFileStorage(path).write(&Document{Providers: map[string]Provider{"gemma4": {Enabled: true}}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"providers\": {\n    \"gemma4\": {\n      \"enabled\": true\n    }\n  }\n}\n"
	if string(data) != want {
		t.Fatalf("got %q, want %q", data, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v, want 0644", info.Mode().Perm())
	}
}

func TestWriteMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "storage.json")
	if err := newFileStorage(path).write(&Document{}); err == nil {
		t.Fatal("expected error when parent directory is missing")
	}
}

func TestLockCreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "storage.json")
	unlock, err := newFileStorage(path).lock()
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if _, err := os.Stat(path + ".lock"); err != nil {
		t.Fatalf("lock file not created: %v", err)
	}
}

func TestLockIsExclusive(t *testing.T) {
	f := newFileStorage(filepath.Join(t.TempDir(), "storage.json"))
	unlock, err := f.lock()
	if err != nil {
		t.Fatal(err)
	}

	acquired := make(chan struct{})
	go func() {
		unlockSecond, err := f.lock()
		if err != nil {
			t.Error(err)
			close(acquired)
			return
		}
		unlockSecond()
		close(acquired)
	}()

	select {
	case <-acquired:
		t.Fatal("second lock acquired while first was held")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	select {
	case <-acquired:
	case <-time.After(5 * time.Second):
		t.Fatal("second lock not acquired after release")
	}
}

func TestLockFailsWhenDirectoryCannotBeCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newFileStorage(filepath.Join(blocker, "storage.json")).lock(); err == nil {
		t.Fatal("expected error")
	}
}

func TestReadLockedReturnsDocumentAndHoldsLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	f := newFileStorage(path)
	want := &Document{Providers: map[string]Provider{"gemma4": {Enabled: false}}}
	if err := f.write(want); err != nil {
		t.Fatal(err)
	}

	got, unlock, err := f.readLocked()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	lockFile, err := os.OpenFile(path+".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lockFile.Close(); err != nil {
			t.Errorf("closing lock file: %v", err)
		}
	})
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("flock error = %v, want EWOULDBLOCK while lock is held", err)
	}
	unlock()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("lock not released: %v", err)
	}
}

func TestReplaceFileSetsModeAndContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := replaceFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "data" {
		t.Fatalf("content = %q, want data", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestReplaceFileFailsInMissingDirectory(t *testing.T) {
	if err := replaceFile(filepath.Join(t.TempDir(), "missing", "file"), []byte("x"), 0o644); err == nil {
		t.Fatal("expected error")
	}
}
