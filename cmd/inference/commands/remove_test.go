package commands

import (
	"bytes"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/storage"
	"github.com/spf13/cobra"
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
	var stdout bytes.Buffer
	ctx.Stdout = &stdout
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4"}, {Name: "other"}}); err != nil {
		t.Fatal(err)
	}

	if err := execute(Remove(ctx), "gemma4"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got, want := stdout.String(), "Removed gemma4\n"; got != want {
		t.Fatalf("got output %q, want %q", got, want)
	}

	got, err := ctx.Storage.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[string]storage.Provider{"other": {Name: "other", Enabled: true}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestRemoveWithoutStorageEntryFailsWithoutCallingSnapd(t *testing.T) {
	ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))

	err := execute(Remove(ctx), "gemma4")

	if err == nil || !strings.Contains(err.Error(), "provider gemma4 does not exist") {
		t.Fatalf("got %v, want a provider does not exist error", err)
	}
}

func TestRemoveBySnapNameOfARenamedProviderFails(t *testing.T) {
	ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))
	instance := "gemma4"
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4.work", SnapInstanceName: &instance}}); err != nil {
		t.Fatal(err)
	}

	err := execute(Remove(ctx), "gemma4")

	if err == nil || !strings.Contains(err.Error(), "provider gemma4 does not exist") {
		t.Fatalf("got %v, want a provider does not exist error", err)
	}
	if exists, _ := ctx.Storage.ProviderExists("gemma4.work"); !exists {
		t.Fatal("the storage entry must be kept")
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
	var stdout bytes.Buffer
	ctx.Stdout = &stdout
	instance := "gemma4"
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4.work", SnapInstanceName: &instance}}); err != nil {
		t.Fatal(err)
	}

	if err := execute(Remove(ctx), "gemma4.work"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got, want := stdout.String(), "removing gemma4.work: snap \"gemma4\" is not installed\n"; got != want {
		t.Fatalf("got output %q, want %q", got, want)
	}

	if exists, err := ctx.Storage.ProviderExists("gemma4.work"); err != nil || exists {
		t.Fatalf("ProviderExists = %t, %v; want false, nil", exists, err)
	}
}

func TestRemoveFailureKeepsStorageEntry(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSnapdError(w, "snap-change-conflict")
	})
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4"}}); err != nil {
		t.Fatal(err)
	}

	if err := execute(Remove(ctx), "gemma4"); err == nil {
		t.Fatal("expected remove error")
	}

	if exists, err := ctx.Storage.ProviderExists("gemma4"); err != nil || !exists {
		t.Fatalf("ProviderExists = %t, %v; want true, nil", exists, err)
	}
}

func removingSnapd(t *testing.T, snapPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == snapPath:
			writeAccepted(w, "remove")
		case r.Method == http.MethodGet && r.URL.Path == "/v2/changes/remove":
			writeChangeDone(w)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}
}

func TestRemoveByProviderNameRemovesTheStoredSnapInstance(t *testing.T) {
	for _, tt := range []struct {
		instance string
		snapPath string
	}{
		{instance: "gemma4", snapPath: "/v2/snaps/gemma4"},
		{instance: "gemma4_gpu", snapPath: "/v2/snaps/gemma4_gpu"},
	} {
		t.Run(tt.instance, func(t *testing.T) {
			ctx := newInstallRemoveContext(t, removingSnapd(t, tt.snapPath))
			var stdout bytes.Buffer
			ctx.Stdout = &stdout
			if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{
				{Name: "gemma4.work", SnapInstanceName: &tt.instance},
				{Name: "other"},
			}); err != nil {
				t.Fatal(err)
			}

			if err := execute(Remove(ctx), "gemma4.work"); err != nil {
				t.Fatalf("remove: %v", err)
			}
			if got, want := stdout.String(), "Removed gemma4.work ("+tt.instance+" snap)\n"; got != want {
				t.Fatalf("got output %q, want %q", got, want)
			}

			got, err := ctx.Storage.GetProviders()
			if err != nil {
				t.Fatal(err)
			}
			if want := (map[string]storage.Provider{"other": {Name: "other", Enabled: true}}); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestRemoveRefusesStoredInstanceOfASnapOutsideTheCatalog(t *testing.T) {
	ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))
	instance := "firefox"
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4.work", SnapInstanceName: &instance}}); err != nil {
		t.Fatal(err)
	}

	err := execute(Remove(ctx), "gemma4.work")

	if err == nil || !strings.Contains(err.Error(), `unknown inference snap "firefox"`) {
		t.Fatalf("got %v, want an unknown snap error", err)
	}
	if exists, _ := ctx.Storage.ProviderExists("gemma4.work"); !exists {
		t.Fatal("the storage entry must be kept")
	}
}

func TestRemoveUsesTheStoredInstanceOfAProviderNamedAfterAnotherSnap(t *testing.T) {
	ctx := newInstallRemoveContext(t, removingSnapd(t, "/v2/snaps/qwen3-8"))
	ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"gemma4","model_name":"Gemma 4","repo_url":"https://example.com/gemma4"},
		{"snap":"qwen3-8","model_name":"Qwen 3","repo_url":"https://example.com/qwen3-8"}
	]`)
	instance := "qwen3-8"
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4", SnapInstanceName: &instance}}); err != nil {
		t.Fatal(err)
	}

	if err := execute(Remove(ctx), "gemma4"); err != nil {
		t.Fatalf("remove: %v", err)
	}
}

func TestProviderCommandsCompleteProviderNamesFromStorage(t *testing.T) {
	ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))
	instance := "gemma4"
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4.work", SnapInstanceName: &instance}}); err != nil {
		t.Fatal(err)
	}

	for name, cmd := range map[string]*cobra.Command{
		"remove":  Remove(ctx),
		"enable":  Enable(ctx),
		"disable": Disable(ctx),
		"info":    Info(ctx),
	} {
		got, _ := cmd.ValidArgsFunction(cmd, nil, "")
		if !reflect.DeepEqual(got, []string{"gemma4.work"}) {
			t.Errorf("%s: got completions %v, want [gemma4.work]", name, got)
		}
	}
}
