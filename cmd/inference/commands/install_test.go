package commands

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
	"github.com/canonical/inference/internal/storage"
)

func newSnapdHandlerClient(t *testing.T, handler http.HandlerFunc) *snapd.Client {
	t.Helper()
	dir, err := os.MkdirTemp("", "inference-cmd-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "snapd.socket")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	_ = server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return &snapd.Client{Socket: socket}
}

func newInstallRemoveContext(t *testing.T, handler http.HandlerFunc) *common.Context {
	t.Helper()
	ctx, _, _ := newTestContext()
	ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"gemma4","model_name":"Gemma 4","repo_url":"https://example.com/gemma4"}
	]`)
	ctx.SnapdClient = newSnapdHandlerClient(t, handler)
	ctx.Storage = storage.NewWithPath(filepath.Join(t.TempDir(), "storage.json"))
	return ctx
}

func writeAccepted(w http.ResponseWriter, changeID string) {
	w.WriteHeader(http.StatusAccepted)
	_, _ = fmt.Fprintf(w, `{"type":"async","status":"Accepted","status-code":202,"change":%q}`, changeID)
}

func writeChangeDone(w http.ResponseWriter) {
	_, _ = fmt.Fprint(w, `{"type":"sync","status":"OK","result":{"status":"Done","ready":true}}`)
}

func writeSnapdError(w http.ResponseWriter, kind string) {
	w.WriteHeader(http.StatusBadRequest)
	_, _ = fmt.Fprintf(w, `{"type":"error","status":"Bad Request","status-code":400,"result":{"message":"failed","kind":%q}}`, kind)
}

func installingSnapd(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/snaps/gemma4":
			writeAccepted(w, "install")
		case r.Method == http.MethodPost && r.URL.Path == "/v2/interfaces":
			writeAccepted(w, "connect")
		case r.Method == http.MethodGet && (r.URL.Path == "/v2/changes/install" || r.URL.Path == "/v2/changes/connect"):
			writeChangeDone(w)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}
}

func TestInstallAddsProviderToStorage(t *testing.T) {
	ctx := newInstallRemoveContext(t, installingSnapd(t))
	var stdout bytes.Buffer
	ctx.Stdout = &stdout

	if err := execute(Install(ctx), "gemma4"); err != nil {
		t.Fatalf("install: %v", err)
	}
	if got, want := stdout.String(), "Installed gemma4\n"; got != want {
		t.Fatalf("got output %q, want %q", got, want)
	}

	got, err := ctx.Storage.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	instance := "gemma4"
	if want := (map[string]storage.Provider{"gemma4": {Name: "gemma4", Enabled: true, SnapInstanceName: &instance}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestInstallWithNameFlagStoresProviderUnderThatName(t *testing.T) {
	ctx := newInstallRemoveContext(t, installingSnapd(t))
	var stdout bytes.Buffer
	ctx.Stdout = &stdout

	if err := execute(Install(ctx), "gemma4", "--name", "gemma4.work"); err != nil {
		t.Fatalf("install: %v", err)
	}
	if got, want := stdout.String(), "Installed gemma4.work (gemma4 snap)\n"; got != want {
		t.Fatalf("got output %q, want %q", got, want)
	}

	got, err := ctx.Storage.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	instance := "gemma4"
	if want := (map[string]storage.Provider{"gemma4.work": {Name: "gemma4.work", Enabled: true, SnapInstanceName: &instance}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestInstallKeepsExistingProviderSetting(t *testing.T) {
	ctx := newInstallRemoveContext(t, installingSnapd(t))
	if _, err := ctx.Storage.DisableProvider("gemma4"); err != nil {
		t.Fatal(err)
	}

	if err := execute(Install(ctx), "gemma4"); err != nil {
		t.Fatalf("install: %v", err)
	}

	provider, err := ctx.Storage.GetProvider("gemma4")
	if err != nil {
		t.Fatal(err)
	}
	if provider.Enabled {
		t.Fatal("install should not re-enable a disabled provider")
	}
}

func installNeverCallsSnapd(t *testing.T) http.HandlerFunc {
	return func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected snapd request %s %s", r.Method, r.URL.Path)
	}
}

func TestInstallRejectsInvalidNames(t *testing.T) {
	for _, name := range []string{"Gemma4", "gemma_4", "gemma 4", "gemma/4", ".", ".."} {
		t.Run(name, func(t *testing.T) {
			ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))

			if err := execute(Install(ctx), "gemma4", "--name", name); err == nil {
				t.Fatal("expected an error for an invalid name")
			}

			got, err := ctx.Storage.GetProviders()
			if err != nil || len(got) != 0 {
				t.Fatalf("got %+v, %v; want an untouched storage", got, err)
			}
		})
	}
}

func TestInstallRejectsNameInUse(t *testing.T) {
	ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))
	other := "other"
	if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4.work", SnapInstanceName: &other}}); err != nil {
		t.Fatal(err)
	}

	err := execute(Install(ctx), "gemma4", "--name", "gemma4.work")

	if err == nil || !strings.Contains(err.Error(), `provider name "gemma4.work" is already in use`) {
		t.Fatalf("got %v, want a name in use error", err)
	}
}

func TestInstallRejectsSnapAlreadyInstalledUnderAnotherName(t *testing.T) {
	instance := "gemma4"
	for name, stored := range map[string]storage.PartialProvider{
		"with instance name": {Name: "gemma4.work", SnapInstanceName: &instance},
		"legacy entry":       {Name: "gemma4"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))
			if err := ctx.Storage.UpsertProviders([]storage.PartialProvider{stored}); err != nil {
				t.Fatal(err)
			}

			err := execute(Install(ctx), "gemma4", "--name", "gemma4.other")

			if err == nil || !strings.Contains(err.Error(), "gemma4 is already installed as provider") {
				t.Fatalf("got %v, want an already installed error", err)
			}
			if exists, _ := ctx.Storage.ProviderExists("gemma4.other"); exists {
				t.Fatal("the new name must not be stored")
			}
		})
	}
}

func TestInstallRejectsUnknownSnapBeforeAnythingElse(t *testing.T) {
	ctx := newInstallRemoveContext(t, installNeverCallsSnapd(t))

	if err := execute(Install(ctx), "unknown", "--name", "Invalid Name"); err == nil ||
		!strings.Contains(err.Error(), `unknown inference snap "unknown"`) {
		t.Fatalf("got %v, want an unknown snap error", err)
	}
}

func TestInstallFailureRemovesAddedProvider(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSnapdError(w, "snap-not-found")
	})

	if err := execute(Install(ctx), "gemma4"); err == nil {
		t.Fatal("expected install error")
	}

	if exists, err := ctx.Storage.ProviderExists("gemma4"); err != nil || exists {
		t.Fatalf("ProviderExists = %t, %v; want false, nil", exists, err)
	}
}

func TestInstallFailureKeepsExistingProviderSetting(t *testing.T) {
	ctx := newInstallRemoveContext(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSnapdError(w, "snap-not-found")
	})
	if _, err := ctx.Storage.DisableProvider("gemma4"); err != nil {
		t.Fatal(err)
	}

	if err := execute(Install(ctx), "gemma4"); err == nil {
		t.Fatal("expected install error")
	}

	provider, err := ctx.Storage.GetProvider("gemma4")
	if err != nil {
		t.Fatal(err)
	}
	if provider.Enabled {
		t.Fatal("failed install should preserve the disabled provider")
	}
}
