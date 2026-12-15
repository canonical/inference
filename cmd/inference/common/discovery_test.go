package common

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/canonical/inference/internal/snapd"
)

func newDiscoveryContext(t *testing.T, handler http.HandlerFunc) (*Context, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	host, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return &Context{
		SnapdClient: &snapd.Client{Socket: filepath.Join(t.TempDir(), "missing-snapd.socket")},
		HTTPHost:    host,
		HTTPPort:    port,
	}, server
}

func TestTriggerModelDiscoverySendsAPIKeyWhenAuthEnabled(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "api-key.txt")
	if err := os.WriteFile(keyPath, []byte("test-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, _ := newDiscoveryContext(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.Header.Get("Authorization"), "Bearer test-key"; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	ctx.HTTPAuth = true
	ctx.APIKeyPath = keyPath

	if err := TriggerModelDiscovery(context.Background(), ctx); err != nil {
		t.Fatalf("TriggerModelDiscovery: %v", err)
	}
}

func TestTriggerModelDiscoveryDoesNotReadAPIKeyWhenAuthDisabled(t *testing.T) {
	ctx, _ := newDiscoveryContext(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want empty", got)
		}
		w.WriteHeader(http.StatusOK)
	})
	ctx.APIKeyPath = filepath.Join(t.TempDir(), "missing-api-key.txt")

	if err := TriggerModelDiscovery(context.Background(), ctx); err != nil {
		t.Fatalf("TriggerModelDiscovery: %v", err)
	}
}

func TestTriggerModelDiscoveryRequiresAPIKeyPathWhenAuthEnabled(t *testing.T) {
	ctx, _ := newDiscoveryContext(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("discovery request must not be sent without an API key path")
		w.WriteHeader(http.StatusOK)
	})
	ctx.HTTPAuth = true

	err := TriggerModelDiscovery(context.Background(), ctx)
	if err == nil || err.Error() != "reading API key from \"\": open : no such file or directory" {
		t.Fatalf("got error %v, want no such file or directory error", err)
	}
}
