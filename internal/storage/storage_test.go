package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNew(t *testing.T) {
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
			if got := New().(*fileStorage).path; got != tt.want {
				t.Fatalf("Path = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStorageGetProvidersReloadsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	c := NewWithPath(path)
	for _, enabled := range []bool{true, false} {
		want := map[string]Provider{"remote": {Enabled: enabled}}
		if err := writeDocument(path, &Document{Providers: want}); err != nil {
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

func TestEnableAndDisableProviderValidateName(t *testing.T) {
	for _, tt := range []struct {
		name    string
		wantErr bool
	}{
		{name: "provider.example-v1"},
		{name: "", wantErr: true},
		{name: ".", wantErr: true},
		{name: "..", wantErr: true},
		{name: "provider..name", wantErr: true},
		{name: "../victim", wantErr: true},
		{name: "nested/provider", wantErr: true},
		{name: `nested\provider`, wantErr: true},
		{name: "provider\x00name", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
			if _, err := c.EnableProvider(tt.name); (err != nil) != tt.wantErr {
				t.Fatalf("EnableProvider error = %v, wantErr %t", err, tt.wantErr)
			}
			if _, err := c.DisableProvider(tt.name); (err != nil) != tt.wantErr {
				t.Fatalf("DisableProvider error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestReadInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := NewWithPath(path)
	if _, err := c.GetProviders(); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestProviderJSONContract(t *testing.T) {
	const data = `{"providers":{"gemma4":{"enabled":true},"qwen3-8":{"enabled":false}}}`
	var doc Document
	if err := json.Unmarshal([]byte(data), &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]Provider{"gemma4": {Enabled: true}, "qwen3-8": {Enabled: false}}
	if !reflect.DeepEqual(doc.Providers, want) {
		t.Fatalf("got %+v, want %+v", doc.Providers, want)
	}
	got, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != data {
		t.Fatalf("got JSON %s, want %s", got, data)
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
