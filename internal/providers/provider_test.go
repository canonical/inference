package providers

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
)

func TestProviderInstalled(t *testing.T) {
	tests := []struct {
		name string
		p    Provider
		want bool
	}{
		{name: "unknown snap", p: Provider{Backend: BackendSnap, State: StateUnknown}, want: false},
		{name: "not installed snap", p: Provider{Backend: BackendSnap, State: StateNotInstalled}, want: false},
		{name: "disabled snap", p: Provider{Backend: BackendSnap, State: StateDisabled}, want: true},
		{name: "enabled snap", p: Provider{Backend: BackendSnap, State: StateEnabled}, want: true},
		{name: "configured OpenAI provider", p: Provider{Backend: BackendProxy}, want: true},
		{name: "unknown provider backend", p: Provider{Backend: ProviderBackend("unknown")}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.p.Installed(); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestList(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"gemma4","model_name":"Gemma 4","repo_url":"https://example.com/gemma4"},
		{"snap":"qwen3","model_name":"Qwen 3","repo_url":"https://example.com/qwen3"},
		{"snap":"smollm2","model_name":"SmolLM2","repo_url":"https://example.com/smollm2"}
	]`)
	client, _ := snapd.NewFakeServer(t, map[string]string{
		"gemma4": snapd.SnapStatusActive,
		"qwen3":  snapd.SnapStatusInstalled,
	})

	t.Run("all providers", func(t *testing.T) {
		got, err := NewService(catalog, client, "", nil).List(context.Background())
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		want := []Provider{
			{Name: "gemma4", SnapInstanceName: "gemma4", Backend: BackendSnap, State: StateEnabled, Connection: ConnectionNotConnected},
			{Name: "qwen3", SnapInstanceName: "qwen3", Backend: BackendSnap, State: StateDisabled, Connection: ConnectionNotConnected},
			{Name: "smollm2", SnapInstanceName: "smollm2", Backend: BackendSnap, State: StateNotInstalled, Connection: ConnectionNotConnected},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d providers, want %d: %+v", len(got), len(want), got)
		}
		for i := range want {
			if !reflect.DeepEqual(got[i], want[i]) {
				t.Fatalf("provider %d: got %+v, want %+v", i, got[i], want[i])
			}
		}
	})

	t.Run("installed only", func(t *testing.T) {
		got, err := NewService(catalog, client, "", nil).ListInstalled(context.Background())
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		want := []Provider{
			{Name: "gemma4", SnapInstanceName: "gemma4", Backend: BackendSnap, State: StateEnabled, Connection: ConnectionNotConnected},
			{Name: "qwen3", SnapInstanceName: "qwen3", Backend: BackendSnap, State: StateDisabled, Connection: ConnectionNotConnected},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d providers, want %d: %+v", len(got), len(want), got)
		}
		for i := range want {
			if !reflect.DeepEqual(got[i], want[i]) {
				t.Fatalf("provider %d: got %+v, want %+v", i, got[i], want[i])
			}
		}
	})

	t.Run("searching one provider doesn't query others", func(t *testing.T) {
		client, requests := snapd.NewFakeServer(t, map[string]string{
			"gemma4": snapd.SnapStatusActive,
			"qwen3":  snapd.SnapStatusInstalled,
		})

		got, err := NewService(catalog, client, "", nil).Find(context.Background(), "gemma4")
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		want := Provider{
			Name:             "gemma4",
			SnapInstanceName: "gemma4",
			Backend:          BackendSnap,
			State:            StateEnabled,
			Connection:       ConnectionNotConnected,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("provider: got %+v, want %+v", got, want)
		}

		// filtering happens before the snapd lookup
		if n := requests.Load(); n != 1 {
			t.Fatalf("expected exactly 1 snapd request, got %d", n)
		}
	})
}

func TestFind(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"gemma4","model_name":"Gemma 4","repo_url":"https://example.com/gemma4"},
		{"snap":"qwen3","model_name":"Qwen 3","repo_url":"https://example.com/qwen3"}
	]`)
	client, requests := snapd.NewFakeServer(t, map[string]string{
		"gemma4": snapd.SnapStatusActive,
		"qwen3":  snapd.SnapStatusInstalled,
	})

	t.Run("matching provider", func(t *testing.T) {
		got, err := NewService(catalog, client, "", nil).Find(context.Background(), "gemma4")
		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		want := Provider{Name: "gemma4", SnapInstanceName: "gemma4", Backend: BackendSnap, State: StateEnabled, Connection: ConnectionNotConnected}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}

		// filtering happens before the snapd lookup
		if n := requests.Load(); n != 1 {
			t.Fatalf("expected exactly 1 snapd request, got %d", n)
		}
	})

	t.Run("nothing matches", func(t *testing.T) {
		_, err := NewService(catalog, client, "", nil).Find(context.Background(), "oopsie-daisy")
		if err == nil {
			t.Fatal("expected an error for an unknown provider")
		}
		if !strings.Contains(err.Error(), "oopsie-daisy") {
			t.Fatalf("expected error to mention the requested name, got: %v", err)
		}
	})

	t.Run("empty provider", func(t *testing.T) {
		_, err := NewService(catalog, client, "", nil).Find(context.Background(), "")
		if err == nil {
			t.Fatal("expected an error for an empty provider")
		}
	})
}

func TestFindReturnsCatalogEngines(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"gemma4","model_name":"Gemma 4","repo_url":"https://example.com/gemma4",
		 "engines":[{"name":"cpu","runtime":"llamacpp","default_model":"gemma4-e4b","models":["gemma4-e2b","gemma4-e4b"]}]},
		{"snap":"smollm2","model_name":"SmolLM2","repo_url":"https://example.com/smollm2",
		 "engines":[{"name":"cpu","runtime":"llamacpp","default_model":"smollm2-135m","models":["smollm2-135m"]}]}
	]`)
	root := t.TempDir()
	writeProviderEnv(t, root, "smollm2-mount", "OPENAI_BASE_URL=http://localhost:8080/v1\nSNAP_INSTANCE_NAME=smollm2\n")
	writeProviderEnv(t, root, "custom-mount", "OPENAI_BASE_URL=http://localhost:8081/v1\nSNAP_INSTANCE_NAME=custom\n")
	client, _ := snapd.NewFakeServer(t, map[string]string{
		"smollm2": snapd.SnapStatusActive,
		"custom":  snapd.SnapStatusActive,
	})

	t.Run("catalog snap that is not installed", func(t *testing.T) {
		got, err := NewService(catalog, client, root, nil).Find(context.Background(), "gemma4")
		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		want := []Engine{
			{Name: "cpu", Runtime: "llamacpp", DefaultModel: "gemma4-e4b", Models: []string{"gemma4-e2b", "gemma4-e4b"}},
		}
		if !reflect.DeepEqual(got.Engines, want) {
			t.Fatalf("got %+v, want %+v", got.Engines, want)
		}
	})

	t.Run("catalog snap that is also connected", func(t *testing.T) {
		got, err := NewService(catalog, client, root, nil).Find(context.Background(), "smollm2")
		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		want := []Engine{
			{Name: "cpu", Runtime: "llamacpp", DefaultModel: "smollm2-135m", Models: []string{"smollm2-135m"}},
		}
		if !reflect.DeepEqual(got.Engines, want) {
			t.Fatalf("got %+v, want %+v", got.Engines, want)
		}
		if got.BaseURL != "http://localhost:8080/v1" {
			t.Fatalf("got BaseURL %q, want %q", got.BaseURL, "http://localhost:8080/v1")
		}
	})

	t.Run("connected snap missing from the catalog", func(t *testing.T) {
		got, err := NewService(catalog, client, root, nil).Find(context.Background(), "custom")
		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		if got.Engines != nil {
			t.Fatalf("got %+v, want no engines", got.Engines)
		}
	})
}

func TestListTreatsMissingCatalogAsEmpty(t *testing.T) {
	client, _ := snapd.NewFakeServer(t, nil)

	for _, catalog := range []*snapcatalog.Reader{
		{},
		{Path: filepath.Join(t.TempDir(), "missing.json")},
	} {
		got, err := NewService(catalog, client, "", nil).List(context.Background())
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %+v, want no providers", got)
		}
	}
}

func TestListReturnsMalformedCatalogError(t *testing.T) {
	catalog := snapcatalog.WriteFakeCatalog(t, "not json")
	client, _ := snapd.NewFakeServer(t, nil)

	if _, err := NewService(catalog, client, "", nil).List(context.Background()); err == nil {
		t.Fatal("expected malformed catalog error")
	}
}

func TestSnapStatusToProviderState(t *testing.T) {
	tests := []struct {
		name       string
		snapStatus string
		want       LifecycleState
		wantErr    bool
	}{
		{
			name:       "not installed",
			snapStatus: snapd.StatusNotInstalled,
			want:       StateNotInstalled,
		},
		{
			name:       "active",
			snapStatus: snapd.SnapStatusActive,
			want:       StateEnabled,
		},
		{
			name:       "installed",
			snapStatus: snapd.SnapStatusInstalled,
			want:       StateDisabled,
		},
		{
			name:       "unexpected status",
			snapStatus: "bogus",
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := snapStatusToProviderState(tt.snapStatus)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("got nil error, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("got unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
