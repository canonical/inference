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
			if got := filePath(); got != tt.want {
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
