package common

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/storage"
	"github.com/spf13/cobra"
)

func TestIsSnap(t *testing.T) {
	for _, test := range []struct {
		name     string
		snap     string
		snapName string
		want     bool
	}{
		{name: "inference snap", snap: "/snap/inference/current", snapName: InferenceSnapName, want: true},
		{name: "outside snap", snapName: InferenceSnapName},
		{name: "different snap", snap: "/snap/other/current", snapName: "other"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("SNAP", test.snap)
			t.Setenv("SNAP_NAME", test.snapName)

			if got := IsSnap(); got != test.want {
				t.Fatalf("got %t, want %t", got, test.want)
			}
		})
	}
}

func TestValidateSnapName(t *testing.T) {
	path := filepath.Join(t.TempDir(), snapcatalog.Filename)
	if err := os.WriteFile(path, []byte(`[{"snap":"smollm2"}]`), 0o600); err != nil {
		t.Fatalf("writing catalog: %v", err)
	}
	catalog := &snapcatalog.Reader{Path: path}

	if err := ValidateSnapName(catalog, "smollm2"); err != nil {
		t.Fatalf("validating known snap: %v", err)
	}
	err := ValidateSnapName(catalog, "unrelated-snap")
	if err == nil || !strings.Contains(err.Error(), `unknown inference snap "unrelated-snap"`) {
		t.Fatalf("got %v, want unknown snap error", err)
	}
}

func TestCompleteProviderNames(t *testing.T) {
	store := storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	instance := "qwen3-8"
	if err := store.UpsertProviders([]storage.PartialProvider{
		{Name: "qwen3.8", SnapInstanceName: &instance},
		{Name: "gemma4"},
		{Name: "qwen3-8-gpu"},
	}); err != nil {
		t.Fatal(err)
	}
	complete := CompleteProviderNames(&Context{Storage: store})

	for _, test := range []struct {
		name       string
		args       []string
		toComplete string
		want       []string
	}{
		{name: "all names sorted", want: []string{"gemma4", "qwen3-8-gpu", "qwen3.8"}},
		{name: "prefix", toComplete: "qwen", want: []string{"qwen3-8-gpu", "qwen3.8"}},
		{name: "no match", toComplete: "x", want: []string{}},
		{name: "only the first argument is completed", args: []string{"gemma4"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, directive := complete(nil, test.args, test.toComplete)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %v, want %v", got, test.want)
			}
			if directive != cobra.ShellCompDirectiveNoFileComp {
				t.Fatalf("got directive %v, want NoFileComp", directive)
			}
		})
	}
}

func TestCompleteProviderNamesFailsOnUnreadableStorage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, directive := CompleteProviderNames(&Context{Storage: storage.NewWithPath(path)})(nil, nil, "")

	if directive != cobra.ShellCompDirectiveError {
		t.Fatalf("got directive %v, want Error", directive)
	}
}
