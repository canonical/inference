package commands

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
	"github.com/canonical/inference/internal/storage"
	"github.com/spf13/cobra"
)

type enableFixture struct {
	ctx        *common.Context
	stdout     func() string
	stderr     func() string
	storage    *storage.Storage
	discovered *atomic.Int32
}

func newEnableFixture(t *testing.T) enableFixture {
	t.Helper()
	ctx, stdout, stderr := newTestContext()
	ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"gemma4","model_name":"Gemma 4","repo_url":"https://example.com/gemma4"},
		{"snap":"qwen3","model_name":"Qwen 3","repo_url":"https://example.com/qwen3"}
	]`)
	ctx.SnapdClient = newEnableSnapdClient(t, map[string]string{"gemma4": snapd.SnapStatusActive}, true)
	ctx.Storage = &storage.Storage{Path: filepath.Join(t.TempDir(), "storage.json")}

	var discovered atomic.Int32
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			discovered.Add(1)
		}
		_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
	}))
	t.Cleanup(daemon.Close)
	setDaemonAddress(t, ctx, daemon.URL)

	return enableFixture{
		ctx:        ctx,
		stdout:     stdout.String,
		stderr:     stderr.String,
		storage:    ctx.Storage,
		discovered: &discovered,
	}
}

func newEnableSnapdClient(t *testing.T, snapStatuses map[string]string, serviceActive bool) *snapd.Client {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "snapd.socket")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/apps" {
			_, _ = fmt.Fprintf(w, `{"type":"sync","status":"OK","result":[{"snap":"inference","name":"d","active":%t}]}`, serviceActive)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/v2/snaps/")
		status, ok := snapStatuses[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"type":"error","status":"Not Found","status-code":404,"result":{"message":"snap not found","kind":"snap-not-found"}}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"type":"sync","status":"OK","result":{"name":%q,"status":%q}}`, name, status)
	}))
	_ = server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return &snapd.Client{Socket: socket}
}

func setDaemonAddress(t *testing.T, ctx *common.Context, rawURL string) {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	ctx.HTTPHost, ctx.HTTPPort, err = net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
}

func TestEnableAlreadyEnabledSucceeds(t *testing.T) {
	f := newEnableFixture(t)

	if err := execute(Enable(f.ctx), "gemma4"); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if got, want := f.stdout(), "gemma4 is already enabled\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestEnableDisableRejectUnknownAndNotInstalledProviders(t *testing.T) {
	commands := map[string]func(*common.Context) *cobra.Command{"enable": Enable, "disable": Disable}
	for commandName, command := range commands {
		for name, wantErr := range map[string]string{
			"unknown": "unknown provider",
			"qwen3":   "not installed",
		} {
			f := newEnableFixture(t)
			err := execute(command(f.ctx), name)
			if err == nil || !strings.Contains(err.Error(), wantErr) {
				t.Fatalf("%s %s: got error %v, want containing %q", commandName, name, err, wantErr)
			}
			if f.discovered.Load() != 0 {
				t.Fatalf("%s %s: model discovery should not be triggered on failure", commandName, name)
			}
		}
	}
}

func TestEnableRequiresOneArgument(t *testing.T) {
	f := newEnableFixture(t)
	if err := execute(Enable(f.ctx)); err == nil {
		t.Fatal("expected error without arguments")
	}
	if err := execute(Disable(f.ctx), "a", "b"); err == nil {
		t.Fatal("expected error with two arguments")
	}
}
