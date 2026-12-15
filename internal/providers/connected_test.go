package providers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
	"github.com/canonical/inference/internal/storage"
)

func writeProviderEnv(t *testing.T, root, name, contents string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("creating provider directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "provider.env"), []byte(contents), 0o644); err != nil {
		t.Fatalf("writing provider.env: %v", err)
	}
}

func TestConnectedSnapProviders(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "custom", `
		# custom provider
		OPENAI_BASE_URL="https://user:password@example.com/v1/?region=eu#backend"
		SNAP_INSTANCE_NAME=custom
	`)

	got, issues, err := ConnectedSnapProviders(root)
	if err != nil {
		t.Fatalf("ConnectedSnapProviders: %v", err)
	}
	want := Provider{
		Name:             "custom",
		SnapInstanceName: "custom",
		Backend:          BackendSnap,
		State:            StateUnknown,
		Connection:       ConnectionConnected,
		BaseURL:          "https://user:password@example.com/v1/?region=eu#backend",
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("got %+v, want [%+v]", got, want)
	}
	if len(issues) != 0 {
		t.Fatalf("got issues %+v, want none", issues)
	}
}

func TestConnectedSnapProvidersMissingRoot(t *testing.T) {
	got, issues, err := ConnectedSnapProviders(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("ConnectedSnapProviders: %v", err)
	}
	if len(got) != 0 || len(issues) != 0 {
		t.Fatalf("got providers=%v issues=%v, want empty", got, issues)
	}
}

func TestConnectedSnapProvidersRejectsInvalidEntries(t *testing.T) {
	tests := []struct {
		name string
		env  *string
		want string
	}{
		{
			name: "missing provider.env",
			want: "Cannot use shared provider: missing provider.env in %[1]s/custom/",
		},
		{
			name: "missing base URL",
			env:  ptr("SNAP_INSTANCE_NAME=custom\nUNIX_SOCKET=x.sock\n"),
			want: "Cannot use shared provider: missing OPENAI_BASE_URL in %[1]s/custom/provider.env",
		},
		{
			name: "empty base URL",
			env:  ptr("SNAP_INSTANCE_NAME=custom\nOPENAI_BASE_URL=\n"),
			want: "Cannot use shared provider: missing OPENAI_BASE_URL in %[1]s/custom/provider.env",
		},
		{
			name: "base URL with an unsupported scheme",
			env:  ptr("SNAP_INSTANCE_NAME=custom\nOPENAI_BASE_URL=ftp://example.com\n"),
			want: "Cannot use shared provider: invalid OPENAI_BASE_URL in %[1]s/custom/provider.env: scheme must be http or https",
		},
		{
			name: "base URL without a host",
			env:  ptr("SNAP_INSTANCE_NAME=custom\nOPENAI_BASE_URL=http:///v1\n"),
			want: "Cannot use shared provider: invalid OPENAI_BASE_URL in %[1]s/custom/provider.env: has no host",
		},
		{
			name: "missing snap instance name",
			env:  ptr("OPENAI_BASE_URL=http://localhost:8081/v1\n"),
			want: "Cannot use shared provider: missing SNAP_INSTANCE_NAME in %[1]s/custom/provider.env",
		},
		{
			name: "unreadable env file",
			env:  ptr("SNAP_INSTANCE_NAME='unterminated\n"),
			want: "Cannot use shared provider: cannot read %[1]s/custom/provider.env: ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if tt.env == nil {
				if err := os.Mkdir(filepath.Join(root, "custom"), 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				writeProviderEnv(t, root, "custom", *tt.env)
			}

			got, issues, err := ConnectedSnapProviders(root)
			if err != nil {
				t.Fatalf("ConnectedSnapProviders: %v", err)
			}
			if len(got) != 0 {
				t.Fatalf("got providers %+v, want the entry to be rejected", got)
			}
			want := fmt.Sprintf(tt.want, root)
			if len(issues) != 1 || !strings.HasPrefix(issues[0].Details, want) {
				t.Fatalf("got issues %+v, want one starting with %q", issues, want)
			}
		})
	}
}

func TestConnectedSnapProvidersDoesNotLeakCredentialsInIssues(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "custom", "SNAP_INSTANCE_NAME=custom\nOPENAI_BASE_URL=http://user:secret@exa mple.com/v1\n")

	_, issues, err := ConnectedSnapProviders(root)
	if err != nil {
		t.Fatalf("ConnectedSnapProviders: %v", err)
	}
	if len(issues) != 1 || !strings.Contains(issues[0].Details, "invalid OPENAI_BASE_URL") ||
		strings.Contains(issues[0].Details, "secret") {
		t.Fatalf("got issues %+v, want an invalid URL issue without the credentials", issues)
	}
}

func TestConnectedSnapProvidersReadSnapInstanceName(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "a", "SNAP_NAME=gemma4\nSNAP_INSTANCE_NAME=gemma4_2\nOPENAI_BASE_URL=http://localhost:8080/v1\n")
	writeProviderEnv(t, root, "b", "SNAP_NAME=qwen3\nSNAP_INSTANCE_NAME=qwen3\nOPENAI_BASE_URL=http://localhost:8081/v1\n")

	got, issues, err := ConnectedSnapProviders(root)
	if err != nil {
		t.Fatalf("ConnectedSnapProviders: %v", err)
	}
	if len(issues) != 0 || len(got) != 2 {
		t.Fatalf("got providers %+v and issues %+v, want two providers without issues", got, issues)
	}
	if got[0].Name != "gemma4_2" || got[0].SnapInstanceName != "gemma4_2" {
		t.Fatalf("got %+v, want name gemma4_2 and snap instance name gemma4_2", got[0])
	}
	if got[1].Name != "qwen3" || got[1].SnapInstanceName != "qwen3" {
		t.Fatalf("got %+v, want name and snap instance name qwen3", got[1])
	}
}

func TestApplyStoredNames(t *testing.T) {
	instance := func(name string) *string { return &name }
	connected := []connectedProvider{
		{Provider: Provider{Name: "gemma4", SnapInstanceName: "gemma4"}, envPath: "/share/a/provider.env"},
		{Provider: Provider{Name: "qwen3-8", SnapInstanceName: "qwen3-8"}, envPath: "/share/b/provider.env"},
		{Provider: Provider{Name: "other", SnapInstanceName: "other"}, envPath: "/share/c/provider.env"},
	}
	stored := map[string]storage.Provider{
		"qwen3.8": {Enabled: true, SnapInstanceName: instance("qwen3-8")},
		"other":   {Enabled: true},
	}

	resolved, issues := applyStoredNames(connected, stored)
	if len(issues) != 0 {
		t.Fatalf("got issues %+v, want none", issues)
	}
	var names []string
	for _, provider := range resolved {
		names = append(names, provider.Name)
	}
	if want := []string{"gemma4", "other", "qwen3.8"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("got names %v, want %v", names, want)
	}
}

func TestApplyStoredNamesRejectsDuplicateNames(t *testing.T) {
	instance := func(name string) *string { return &name }
	connected := []connectedProvider{
		{Provider: Provider{Name: "foo", SnapInstanceName: "foo"}, envPath: "/share/a/provider.env"},
		{Provider: Provider{Name: "bar", SnapInstanceName: "bar"}, envPath: "/share/b/provider.env"},
	}
	stored := map[string]storage.Provider{"foo": {Enabled: true, SnapInstanceName: instance("bar")}}

	resolved, issues := applyStoredNames(connected, stored)
	if len(resolved) != 1 || resolved[0].SnapInstanceName != "bar" {
		t.Fatalf("got %+v, want only the provider stored as foo", resolved)
	}
	want := []Issue{{Details: `Cannot use shared provider: duplicate provider name "foo" in /share/a/provider.env, already defined in /share/b/provider.env`}}
	if resolved[0].Name != "foo" {
		t.Fatalf("got name %q, want foo", resolved[0].Name)
	}
	if !reflect.DeepEqual(issues, want) {
		t.Fatalf("got issues %+v, want %+v", issues, want)
	}
}

func TestConnectedSnapProvidersKeepsFirstProviderOnDuplicateSnapName(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "a", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=same\n")
	writeProviderEnv(t, root, "b", "OPENAI_BASE_URL=http://localhost:8081/v1\nSNAP_INSTANCE_NAME=same\n")
	writeProviderEnv(t, root, "c", "OPENAI_BASE_URL=http://localhost:8082/v1\nSNAP_INSTANCE_NAME=same\n")

	got, issues, err := ConnectedSnapProviders(root)
	if err != nil {
		t.Fatalf("ConnectedSnapProviders: %v", err)
	}
	if len(got) != 1 || got[0].Name != "same" || got[0].BaseURL != "http://localhost:8080/v1" {
		t.Fatalf("got %+v, want only the first provider", got)
	}
	first := filepath.Join(root, "a", "provider.env")
	wantIssues := []Issue{
		{Details: fmt.Sprintf("Cannot use shared provider: duplicate snap instance name %q in %s, already defined in %s",
			"same", filepath.Join(root, "b", "provider.env"), first)},
		{Details: fmt.Sprintf("Cannot use shared provider: duplicate snap instance name %q in %s, already defined in %s",
			"same", filepath.Join(root, "c", "provider.env"), first)},
	}
	if !reflect.DeepEqual(issues, wantIssues) {
		t.Fatalf("got issues %+v, want %+v", issues, wantIssues)
	}
}

func TestConnectedSnapProvidersRejectedEntryDoesNotTakeTheName(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "a", "SNAP_INSTANCE_NAME=same\n")
	writeProviderEnv(t, root, "b", "OPENAI_BASE_URL=http://localhost:8081/v1\nSNAP_INSTANCE_NAME=same\n")

	got, issues, err := ConnectedSnapProviders(root)
	if err != nil {
		t.Fatalf("ConnectedSnapProviders: %v", err)
	}
	if len(got) != 1 || got[0].BaseURL != "http://localhost:8081/v1" || len(issues) != 1 {
		t.Fatalf("got providers %+v and issues %+v, want the valid provider kept", got, issues)
	}
}

func TestConnectedSnapProvidersKeepsValidProvidersNextToInvalidOnes(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "broken", "SNAP_INSTANCE_NAME=broken\nOPENAI_BASE_URL=not a url\n")
	writeProviderEnv(t, root, "healthy", "SNAP_INSTANCE_NAME=healthy\nOPENAI_BASE_URL=http://localhost:8080/v1\n")
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, issues, err := ConnectedSnapProviders(root)
	if err != nil {
		t.Fatalf("ConnectedSnapProviders: %v", err)
	}
	if len(got) != 1 || got[0].Name != "healthy" {
		t.Fatalf("got %+v, want only the healthy provider", got)
	}
	if len(issues) != 2 {
		t.Fatalf("got issues %+v, want one for each rejected directory", issues)
	}
}

func TestRejectConfiguredCollisions(t *testing.T) {
	connected := []connectedProvider{
		{Provider: Provider{Name: "gemma4"}, envPath: "/share/a/provider.env"},
		{Provider: Provider{Name: "openai"}, envPath: "/share/b/provider.env"},
	}
	configured := []Provider{{Name: "openai", Backend: BackendProxy}}

	accepted, issues := identifyNamingCollisions(connected, configured)
	if len(accepted) != 1 || accepted[0].Name != "gemma4" {
		t.Fatalf("got accepted %+v, want only gemma4", accepted)
	}
	want := []Issue{{Details: `Cannot use shared provider: provider name "openai" in /share/b/provider.env is already used by a configured provider`}}
	if !reflect.DeepEqual(issues, want) {
		t.Fatalf("got issues %+v, want %+v", issues, want)
	}
}

func TestServiceListsAndReportsIssuesSeparately(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "healthy", "SNAP_INSTANCE_NAME=healthy\nOPENAI_BASE_URL=http://localhost:8080/v1\n")
	writeProviderEnv(t, root, "socket-only", "SNAP_INSTANCE_NAME=socket-only\nUNIX_SOCKET=x.sock\n")
	if err := os.Mkdir(filepath.Join(root, "without-env"), 0o755); err != nil {
		t.Fatal(err)
	}
	client, _ := snapd.NewFakeServer(t, map[string]string{"healthy": snapd.SnapStatusActive})
	service := NewService(snapcatalog.WriteFakeCatalog(t, `[]`), client, root, nil)

	list, err := service.ListInstalled(context.Background())
	if err != nil {
		t.Fatalf("ListInstalled: %v", err)
	}
	if len(list) != 1 || list[0].Name != "healthy" || list[0].State != StateEnabled {
		t.Fatalf("got %+v, want only the healthy provider", list)
	}
	if _, err := service.Find(context.Background(), "socket-only"); err == nil {
		t.Fatal("Find returned a rejected provider, want an unknown provider error")
	}

	issues, err := service.Issues(context.Background())
	if err != nil {
		t.Fatalf("Issues: %v", err)
	}
	want := []Issue{
		{Details: fmt.Sprintf("Cannot use shared provider: missing OPENAI_BASE_URL in %s", filepath.Join(root, "socket-only", "provider.env"))},
		{Details: fmt.Sprintf("Cannot use shared provider: missing provider.env in %s/", filepath.Join(root, "without-env"))},
	}
	if !reflect.DeepEqual(issues, want) {
		t.Fatalf("got issues %+v, want %+v", issues, want)
	}
}

func ptr[T any](value T) *T {
	return &value
}

func TestListMergesCatalogAndConnectedProviders(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"published","model_name":"Published","repo_url":"https://example.com/published"},
		{"snap":"disconnected","model_name":"Disconnected","repo_url":"https://example.com/disconnected"}
	]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "published-mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=published\n")
	writeProviderEnv(t, root, "custom-mount", "OPENAI_BASE_URL=http://localhost:8081/v1\nSNAP_INSTANCE_NAME=custom\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{
		"published": snapd.SnapStatusActive,
		"custom":    snapd.SnapStatusInstalled,
	})

	result, err := NewService(catalog, client, root, nil).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []Provider{
		{
			Name:             "custom",
			SnapInstanceName: "custom",
			Backend:          BackendSnap,
			State:            StateDisabled,
			Connection:       ConnectionConnected,
			BaseURL:          "http://localhost:8081/v1",
		},
		{
			Name:             "disconnected",
			SnapInstanceName: "disconnected",
			Backend:          BackendSnap,
			State:            StateNotInstalled,
			Connection:       ConnectionNotConnected,
		},
		{
			Name:             "published",
			SnapInstanceName: "published",
			Backend:          BackendSnap,
			State:            StateEnabled,
			Connection:       ConnectionConnected,
			BaseURL:          "http://localhost:8080/v1",
		},
	}
	if len(result) != len(want) {
		t.Fatalf("got %+v, want %+v", result, want)
	}
	for i := range want {
		if !reflect.DeepEqual(result[i], want[i]) {
			t.Fatalf("provider %d: got %+v, want %+v", i, result[i], want[i])
		}
	}
}

func TestListFailsWhenSnapStatusCannotBeRead(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "custom-mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=custom\n")
	client := &snapd.Client{Socket: filepath.Join(t.TempDir(), "missing.socket")}

	_, err := NewService(catalog, client, root, nil).ListInstalled(context.Background())
	if err == nil {
		t.Fatal("got nil error, want snapd error")
	}
}

func TestListFailsWhenCatalogFails(t *testing.T) {
	root := t.TempDir()
	writeProviderEnv(t, root, "custom-mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=custom\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{"custom": snapd.SnapStatusActive})

	_, err := NewService(snapcatalog.WriteFakeCatalog(t, "not json"), client, root, nil).List(context.Background())
	if err == nil {
		t.Fatal("got nil error, want catalog error")
	}
}

func TestListFailsWhenConnectedSourceFails(t *testing.T) {
	root := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(root, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}

	catalog := snapcatalog.WriteFakeCatalog(t, `[]`)
	client, _ := snapd.NewFakeServer(t, nil)
	_, err := NewService(catalog, client, root, nil).List(context.Background())
	if err == nil {
		t.Fatal("got nil error, want connected source error")
	}
}

func TestListSyncsConnectedProvidersIntoStorage(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "a-mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=a\n")
	writeProviderEnv(t, root, "b-mount", "OPENAI_BASE_URL=http://localhost:8081/v1\nSNAP_INSTANCE_NAME=b\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{
		"a": snapd.SnapStatusActive,
		"b": snapd.SnapStatusActive,
	})
	instanceA, instanceB := "a", "b"
	want := map[string]storage.Provider{
		"a": {Name: "a", Enabled: false, SnapInstanceName: &instanceA},
		"b": {Name: "b", Enabled: true, SnapInstanceName: &instanceB},
	}
	storage := storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if _, err := storage.DisableProvider("a"); err != nil {
		t.Fatal(err)
	}

	service := NewService(catalog, client, root, storage)
	service.EnableStorageSync()
	result, err := service.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	states := map[string]LifecycleState{}
	for _, provider := range result {
		states[provider.Name] = provider.State
	}
	if states["a"] != StateDisabled || states["b"] != StateEnabled {
		t.Fatalf("got states %v, want a disabled and b enabled", states)
	}
	persisted, err := storage.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("storage providers %+v, want %+v", persisted, want)
	}
}

func TestListSyncKeepsStoredProviderNameForSnapInstance(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=qwen3-8\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{"qwen3-8": snapd.SnapStatusActive})
	instanceName := "qwen3-8"
	store := storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if err := store.UpsertProviders([]storage.PartialProvider{{Name: "qwen3.8", SnapInstanceName: &instanceName}}); err != nil {
		t.Fatal(err)
	}

	service := NewService(catalog, client, root, store)
	service.EnableStorageSync()
	result, err := service.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if len(result) != 1 || result[0].Name != "qwen3.8" || result[0].SnapInstanceName != "qwen3-8" {
		t.Fatalf("got %+v, want one provider named qwen3.8 for snap instance qwen3-8", result)
	}
	persisted, err := store.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]storage.Provider{"qwen3.8": {Name: "qwen3.8", Enabled: true, SnapInstanceName: &instanceName}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("storage providers %+v, want %+v", persisted, want)
	}
}

func TestListSyncFillsSnapInstanceNameOfLegacyStorageEntries(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=gemma4\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{"gemma4": snapd.SnapStatusActive})
	store := storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if _, err := store.DisableProvider("gemma4"); err != nil {
		t.Fatal(err)
	}

	service := NewService(catalog, client, root, store)
	service.EnableStorageSync()
	if _, err := service.List(context.Background()); err != nil {
		t.Fatalf("List: %v", err)
	}

	persisted, err := store.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	instanceName := "gemma4"
	want := map[string]storage.Provider{"gemma4": {Name: "gemma4", Enabled: false, SnapInstanceName: &instanceName}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("storage providers %+v, want %+v", persisted, want)
	}
}

func TestListReadsStorageOnEveryCall(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "a-mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=a\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{"a": snapd.SnapStatusActive})
	storage := storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	service := NewService(catalog, client, root, storage)

	for _, enabled := range []bool{true, false, true} {
		var err error
		if enabled {
			_, err = storage.EnableProvider("a")
		} else {
			_, err = storage.DisableProvider("a")
		}
		if err != nil {
			t.Fatal(err)
		}
		provider, err := service.Find(context.Background(), "a")
		if err != nil {
			t.Fatal(err)
		}
		if got := provider.State == StateEnabled; got != enabled {
			t.Fatalf("enabled = %t, want %t", got, enabled)
		}
	}
}

func TestListKeepsDisabledProvidersInstalled(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[{"snap":"a","model_name":"A","repo_url":"https://example.com/a"}]`)
	client, _ := snapd.NewFakeServer(t, map[string]string{"a": snapd.SnapStatusActive})
	storage := storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if _, err := storage.DisableProvider("a"); err != nil {
		t.Fatal(err)
	}

	result, err := NewService(catalog, client, "", storage).ListInstalled(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].State != StateDisabled {
		t.Fatalf("got %+v, want one disabled provider", result)
	}
}

func TestListWithoutStorageSyncDoesNotWriteStorage(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "a-mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=a\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{"a": snapd.SnapStatusActive})
	storagePath := filepath.Join(t.TempDir(), "storage.json")
	storage := storage.NewWithPath(storagePath)

	result, err := NewService(catalog, client, root, storage).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(result) != 1 || result[0].State != StateEnabled {
		t.Fatalf("got %+v, want one enabled provider", result)
	}
	if _, err := os.Stat(storagePath); !os.IsNotExist(err) {
		t.Fatalf("storage file should not be created, stat error = %v", err)
	}
}
