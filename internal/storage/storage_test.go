package storage

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fakeFile struct {
	doc      Document
	readErr  error
	writeErr error
	writes   int
}

func (f *fakeFile) read() (*Document, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	doc := newDocument()
	maps.Copy(doc.Providers, f.doc.Providers)
	return &doc, nil
}

func (f *fakeFile) readLocked() (*Document, func(), error) {
	doc, err := f.read()
	if err != nil {
		return nil, nil, err
	}
	return doc, func() {}, nil
}

func (f *fakeFile) write(doc *Document) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.writes++
	stored := newDocument()
	maps.Copy(stored.Providers, doc.Providers)
	f.doc = stored
	return nil
}

func newTestStorage() (Storage, *fakeFile) {
	f := &fakeFile{doc: newDocument()}
	return &documentStorage{file: f}, f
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

func TestGetProvidersReadsFromFile(t *testing.T) {
	s, f := newTestStorage()
	for _, enabled := range []bool{true, false} {
		want := map[string]Provider{"remote": {Enabled: enabled}}
		f.doc = Document{Providers: want}
		got, err := s.GetProviders()
		if err != nil {
			t.Fatalf("GetProviders: %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

func TestGetProvidersOfEmptyDocumentIsEmpty(t *testing.T) {
	s, _ := newTestStorage()
	providers, err := s.GetProviders()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if providers == nil || len(providers) != 0 {
		t.Fatalf("expected non-nil empty providers, got %v", providers)
	}
}

func TestStoragePropagatesFileErrors(t *testing.T) {
	readErr := errors.New("read failed")
	writeErr := errors.New("write failed")
	s, f := newTestStorage()

	f.readErr = readErr
	for name, call := range map[string]func() error{
		"GetProviders":        func() error { _, err := s.GetProviders(); return err },
		"ProviderExists":      func() error { _, err := s.ProviderExists("gemma4"); return err },
		"AddMissingProviders": func() error { return s.AddMissingProviders([]string{"gemma4"}) },
		"EnableProvider":      func() error { _, err := s.EnableProvider("gemma4"); return err },
		"DisableProvider":     func() error { _, err := s.DisableProvider("gemma4"); return err },
		"RemoveProvider":      func() error { return s.RemoveProvider("gemma4") },
	} {
		if err := call(); !errors.Is(err, readErr) {
			t.Errorf("%s: error = %v, want %v", name, err, readErr)
		}
	}

	f.readErr = nil
	f.doc = Document{Providers: map[string]Provider{"gemma4": {Enabled: true}}}
	f.writeErr = writeErr
	for name, call := range map[string]func() error{
		"AddMissingProviders": func() error { return s.AddMissingProviders([]string{"qwen3"}) },
		"DisableProvider":     func() error { _, err := s.DisableProvider("gemma4"); return err },
		"RemoveProvider":      func() error { return s.RemoveProvider("gemma4") },
	} {
		if err := call(); !errors.Is(err, writeErr) {
			t.Errorf("%s: error = %v, want %v", name, err, writeErr)
		}
	}
}

func TestEnableAndDisableProviderRejectInvalidNames(t *testing.T) {
	s, f := newTestStorage()
	if _, err := s.EnableProvider("../victim"); err == nil {
		t.Fatal("EnableProvider: expected error for invalid name")
	}
	if _, err := s.DisableProvider("../victim"); err == nil {
		t.Fatal("DisableProvider: expected error for invalid name")
	}
	if f.writes != 0 {
		t.Fatalf("writes = %d, want 0", f.writes)
	}
}

func TestAddMissingProviders(t *testing.T) {
	s, _ := newTestStorage()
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
	s, f := newTestStorage()
	if err := s.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}
	if f.writes != 1 {
		t.Fatalf("writes = %d, want 1", f.writes)
	}

	if err := s.AddMissingProviders([]string{"gemma4"}); err != nil {
		t.Fatal(err)
	}
	if f.writes != 1 {
		t.Fatalf("storage was rewritten although no provider was missing (writes = %d)", f.writes)
	}
}

func TestAddMissingProvidersRejectsInvalidNames(t *testing.T) {
	s, f := newTestStorage()
	if err := s.AddMissingProviders([]string{"ok", "../bad"}); err == nil {
		t.Fatal("expected error for invalid name")
	}
	if f.writes != 0 {
		t.Fatalf("expected no writes, got %d", f.writes)
	}
}

func TestEnableAndDisableProvider(t *testing.T) {
	s, _ := newTestStorage()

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
	s, _ := newTestStorage()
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
