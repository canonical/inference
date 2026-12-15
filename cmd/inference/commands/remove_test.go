package commands

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/canonical/inference/internal/storage"
)

func TestRemoveDeletesProviderFromStorage(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/snaps/gemma4":
			writeAccepted(w, "remove")
		case r.Method == http.MethodGet && r.URL.Path == "/v2/changes/remove":
			writeChangeDone(w)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	if err := ctx.Storage.AddProviders([]storage.Provider{{Name: "gemma4", Enabled: true}, {Name: "other", Enabled: true}}, true); err != nil {
		t.Fatal(err)
	}

	if err := execute(Remove(ctx), "gemma4"); err != nil {
		t.Fatalf("remove: %v", err)
	}

	got, err := ctx.Storage.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	if want := ([]storage.Provider{{Name: "other", Enabled: true}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestRemoveWithoutStorageEntrySucceeds(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/snaps/gemma4":
			writeAccepted(w, "remove")
		case r.Method == http.MethodGet && r.URL.Path == "/v2/changes/remove":
			writeChangeDone(w)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	if err := execute(Remove(ctx), "gemma4"); err != nil {
		t.Fatalf("remove: %v", err)
	}
}

func TestRemoveFailureWithoutStorageEntryDoesNotAddProvider(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSnapdError(w, "unexpected-error")
	})

	if err := execute(Remove(ctx), "gemma4"); err == nil {
		t.Fatal("expected remove error")
	}

	if exists, err := ctx.Storage.ProviderExists("gemma4"); err != nil || exists {
		t.Fatalf("ProviderExists = %t, %v; want false, nil", exists, err)
	}
}

func TestRemoveNotInstalledSnapDeletesStaleStorageEntry(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSnapdError(w, "snap-not-installed")
	})
	if err := ctx.Storage.AddProviders([]storage.Provider{{Name: "gemma4", Enabled: true}}, true); err != nil {
		t.Fatal(err)
	}

	if err := execute(Remove(ctx), "gemma4"); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if exists, err := ctx.Storage.ProviderExists("gemma4"); err != nil || exists {
		t.Fatalf("ProviderExists = %t, %v; want false, nil", exists, err)
	}
}

func TestRemoveFailureKeepsStorageEntry(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSnapdError(w, "snap-change-conflict")
	})
	if err := ctx.Storage.AddProviders([]storage.Provider{{Name: "gemma4", Enabled: true}}, true); err != nil {
		t.Fatal(err)
	}

	if err := execute(Remove(ctx), "gemma4"); err == nil {
		t.Fatal("expected remove error")
	}

	if exists, err := ctx.Storage.ProviderExists("gemma4"); err != nil || !exists {
		t.Fatalf("ProviderExists = %t, %v; want true, nil", exists, err)
	}
}
