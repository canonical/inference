package providers

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
	"github.com/canonical/inference/internal/storage"
)

const qwenCatalog = `[
	{"snap":"qwen3-8","model_name":"Qwen 3","repo_url":"https://example.com/qwen3-8","engines":[
		{"name":"cpu","runtime":"llamacpp","default_model":"qwen3-8b","models":["qwen3-8b"]}
	]}
]`

func newStoreWith(t *testing.T, providers ...storage.PartialProvider) storage.Storage {
	t.Helper()
	store := storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	if err := store.UpsertProviders(providers); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestListUsesStoredNameForConnectedSnap(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, qwenCatalog)
	root := t.TempDir()
	writeProviderEnv(t, root, "mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=qwen3-8\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{"qwen3-8": snapd.SnapStatusActive})
	store := newStoreWith(t, storage.PartialProvider{Name: "qwen3.8", SnapInstanceName: ptr("qwen3-8")})

	got, err := newService(catalog, client, root, store).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if len(got) != 1 {
		t.Fatalf("got %+v, want one provider", got)
	}
	provider := got[0]
	if provider.Name != "qwen3.8" || provider.SnapInstanceName != "qwen3-8" ||
		provider.State != StateEnabled || provider.Connection != ConnectionConnected ||
		provider.BaseURL != "http://localhost:8080/v1" {
		t.Fatalf("got %+v, want connected and enabled qwen3.8 for snap instance qwen3-8", provider)
	}
	if len(provider.Engines) != 1 || provider.Engines[0].Name != "cpu" {
		t.Fatalf("got engines %+v, want the catalog engines of qwen3-8", provider.Engines)
	}
}

func TestListUsesStoredNameForSnapThatIsNotConnected(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, qwenCatalog)
	client, _ := snapd.NewFakeServer(t, map[string]string{"qwen3-8": snapd.SnapStatusActive})
	store := newStoreWith(t, storage.PartialProvider{Name: "qwen3.8", SnapInstanceName: ptr("qwen3-8")})

	got, err := newService(catalog, client, "", store).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if len(got) != 1 || got[0].Name != "qwen3.8" || got[0].State != StateEnabled ||
		got[0].Connection != ConnectionNotConnected || len(got[0].Engines) != 1 {
		t.Fatalf("got %+v, want one not connected qwen3.8 provider with catalog engines", got)
	}
}

func TestListAppliesStoredEnabledStateByProviderName(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, qwenCatalog)
	client, _ := snapd.NewFakeServer(t, map[string]string{"qwen3-8": snapd.SnapStatusActive})
	store := newStoreWith(t, storage.PartialProvider{Name: "qwen3.8", SnapInstanceName: ptr("qwen3-8")})
	if _, err := store.DisableProvider("qwen3.8"); err != nil {
		t.Fatal(err)
	}

	got, err := newService(catalog, client, "", store).Find(context.Background(), "qwen3.8")
	if err != nil {
		t.Fatalf("Find: %v", err)
	}

	if got.State != StateDisabled {
		t.Fatalf("got state %q, want %q", got.State, StateDisabled)
	}
}

func TestListMatchesCatalogBySnapNameOfParallelInstance(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, qwenCatalog)
	client, _ := snapd.NewFakeServer(t, map[string]string{"qwen3-8_gpu": snapd.SnapStatusActive})
	store := newStoreWith(t, storage.PartialProvider{Name: "qwen3.8-gpu", SnapInstanceName: ptr("qwen3-8_gpu")})

	got, err := newService(catalog, client, "", store).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	byName := map[string]Provider{}
	for _, provider := range got {
		byName[provider.Name] = provider
	}
	parallel, ok := byName["qwen3.8-gpu"]
	if !ok || parallel.State != StateEnabled || len(parallel.Engines) != 1 {
		t.Fatalf("got %+v, want qwen3.8-gpu enabled with catalog engines", got)
	}
	if _, listed := byName["qwen3-8"]; listed {
		t.Fatalf("got %+v, want the catalog entry hidden while its snap is installed", got)
	}
}

func TestListKeepsCatalogEntryAvailableWhenSnapIsNotInstalledUnderAnotherName(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, qwenCatalog)
	client, _ := snapd.NewFakeServer(t, map[string]string{})

	got, err := newService(catalog, client, "", newStoreWith(t)).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if len(got) != 1 || got[0].Name != "qwen3-8" || got[0].SnapInstanceName != "qwen3-8" ||
		got[0].State != StateNotInstalled {
		t.Fatalf("got %+v, want the not installed catalog entry", got)
	}
}

func TestListFindsProviderOnlyByStoredName(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, qwenCatalog)
	client, _ := snapd.NewFakeServer(t, map[string]string{"qwen3-8": snapd.SnapStatusActive})
	store := newStoreWith(t, storage.PartialProvider{Name: "qwen3.8", SnapInstanceName: ptr("qwen3-8")})
	service := newService(catalog, client, "", store)

	if _, err := service.Find(context.Background(), "qwen3.8"); err != nil {
		t.Fatalf("Find(qwen3.8): %v", err)
	}
	if _, err := service.Find(context.Background(), "qwen3-8"); err == nil {
		t.Fatal("Find(qwen3-8): want an error, the provider is named qwen3.8")
	}
}

func TestListFriendlyNameEqualToAnotherCatalogSnapKeepsTheInstalledProvider(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"gemma4","model_name":"Gemma 4","repo_url":"https://example.com/gemma4"},
		{"snap":"qwen3-8","model_name":"Qwen 3","repo_url":"https://example.com/qwen3-8"}
	]`)
	client, _ := snapd.NewFakeServer(t, map[string]string{"qwen3-8": snapd.SnapStatusActive})
	store := newStoreWith(t, storage.PartialProvider{Name: "gemma4", SnapInstanceName: ptr("qwen3-8")})

	got, err := newService(catalog, client, "", store).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if len(got) != 1 || got[0].Name != "gemma4" || got[0].SnapInstanceName != "qwen3-8" || got[0].State != StateEnabled {
		t.Fatalf("got %+v, want only the installed provider named gemma4", got)
	}
}
