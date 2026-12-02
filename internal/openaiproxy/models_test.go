package openaiproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/canonical/inference/internal/providers"
	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
	"github.com/canonical/inference/internal/storage"
)

func TestModelsHandlerServesDefaultResponse(t *testing.T) {
	lister := &fakeProviders{}
	handler := NewModelsHandler(lister, nil, discardLogger())

	for _, path := range []string{"/", "/v1", "/v1/"} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))

			if response.Code != http.StatusOK {
				t.Fatalf("got status %d, want 200: %s", response.Code, response.Body.String())
			}
			if got := response.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("got Content-Type %q, want application/json", got)
			}
			if got, want := response.Body.String(), "{\"documentation-url\":\"https://github.com/canonical/inference\"}\n"; got != want {
				t.Errorf("got body %q, want %q", got, want)
			}
		})
	}
	if lister.calls.Load() != 0 {
		t.Fatalf("provider list called %d times, want 0", lister.calls.Load())
	}
}

func TestModelsHandlerRefreshesAndAggregatesProviders(t *testing.T) {
	var firstRequests atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("got path %q, want /v1/models", r.URL.Path)
		}
		request := firstRequests.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data": []map[string]any{
				{"id": "shared", "object": "model", "created": request, "owned_by": "upstream"},
				{"id": "first-only", "object": "model"},
			},
		})
	}))
	defer first.Close()

	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "shared"}, {"id": "second-only"}},
		})
	}))
	defer second.Close()

	root := t.TempDir()
	writeProvider(t, root, "z-provider", "zeta", first.URL+"/v1")
	writeProvider(t, root, "a-provider", "alpha", second.URL+"/v1/")
	handler := NewModelsHandler(connectedProviders{root: root}, first.Client(), slog.New(slog.NewTextHandler(io.Discard, nil)))

	for request := int64(1); request <= 2; request++ {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))

		if response.Code != http.StatusOK {
			t.Fatalf("got status %d, want 200: %s", response.Code, response.Body.String())
		}
		var got modelsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Object != "list" || len(got.Data) != 4 {
			t.Fatalf("got %+v, want four models", got)
		}
		wantIDs := []string{"alpha/second-only", "alpha/shared", "zeta/first-only", "zeta/shared"}
		for i, want := range wantIDs {
			if got.Data[i].ID != want {
				t.Errorf("model %d ID = %q, want %q", i, got.Data[i].ID, want)
			}
			if got.Data[i].Object != "model" {
				t.Errorf("model %d object = %q, want model", i, got.Data[i].Object)
			}
		}
		if got.Data[3].Created != request {
			t.Errorf("refresh %d returned created=%d", request, got.Data[3].Created)
		}
	}
}

func TestModelsHandlerRetrievesModelFromSnapshot(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/models" {
			t.Errorf("got upstream path %q, want /v1/models", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"organization/model","created":1234}]}`))
	}))
	defer upstream.Close()

	handler := NewModelsHandler(&fakeProviders{list: []providers.Provider{{Name: "provider", BaseURL: upstream.URL + "/v1"}}}, upstream.Client(), discardLogger())
	if err := handler.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(
		response,
		httptest.NewRequest(http.MethodGet, "/v1/models/provider/organization/model", nil),
	)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d body %s", response.Code, response.Body.String())
	}
	var got modelOutput
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := modelOutput{
		ID:      "provider/organization/model",
		Object:  "model",
		Created: 1234,
		OwnedBy: "provider",
	}
	if got != want {
		t.Errorf("returned %+v, want %+v", got, want)
	}
	if requests.Load() != 1 {
		t.Errorf("upstream received %d requests, want only the initial model list request", requests.Load())
	}
}

func TestModelsHandlerRejectsUnavailableUnqualifiedAndUnknownModelRetrieval(t *testing.T) {
	first := modelServer(t, "shared")
	defer first.Close()
	second := modelServer(t, "shared")
	defer second.Close()

	handler := NewModelsHandler(&fakeProviders{list: []providers.Provider{
		{Name: "first", BaseURL: first.URL + "/v1"},
		{Name: "second", BaseURL: second.URL + "/v1"},
	}}, first.Client(), discardLogger())

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models/anything", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("request without snapshot got status %d, want 503", response.Code)
	}

	if err := handler.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		method string
		path   string
		code   int
		allow  string
	}{
		{name: "unqualified", method: http.MethodGet, path: "/v1/models/shared", code: http.StatusNotFound},
		{name: "unknown", method: http.MethodGet, path: "/v1/models/missing", code: http.StatusNotFound},
		{name: "empty", method: http.MethodGet, path: "/v1/models/", code: http.StatusNotFound},
		{name: "method", method: http.MethodPost, path: "/v1/models/first/shared", code: http.StatusMethodNotAllowed, allow: http.MethodGet},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
			if response.Code != test.code || response.Header().Get("Allow") != test.allow {
				t.Errorf("got status %d and Allow %q, want %d and %q", response.Code, response.Header().Get("Allow"), test.code, test.allow)
			}
		})
	}
}

func TestModelsHandlerSkipsUnavailableProvider(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"ready"}]}`))
	}))
	defer healthy.Close()

	root := t.TempDir()
	writeProvider(t, root, "healthy", "healthy", healthy.URL+"/v1")
	writeProvider(t, root, "broken", "broken", "http://127.0.0.1:1/v1")
	var logs bytes.Buffer
	handler := NewModelsHandler(connectedProviders{root: root}, healthy.Client(), slog.New(slog.NewTextHandler(&logs, nil)))

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"healthy/ready"`) {
		t.Fatalf("got status %d body %s", response.Code, response.Body.String())
	}
	for _, want := range []string{
		"level=ERROR", `msg="discovering provider models"`, "provider=broken", "error=",
		"request_id=1", "method=GET", "path=/v1/models",
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("missing %q:\n%s", want, logs.String())
		}
	}
}

func TestModelsHandlerSkipsProviderWithoutBaseURL(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"ready"}]}`))
	}))
	defer healthy.Close()

	lister := &fakeProviders{list: []providers.Provider{
		{Name: "catalog-only"},
		{Name: "healthy", BaseURL: healthy.URL + "/v1"},
	}}
	handler := NewModelsHandler(lister, healthy.Client(), slog.New(slog.NewTextHandler(io.Discard, nil)))

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"healthy/ready"`) {
		t.Fatalf("got status %d body %s", response.Code, response.Body.String())
	}
}

func TestModelsHandlerRejectsDuplicateProviderNames(t *testing.T) {
	handler := NewModelsHandler(&fakeProviders{list: []providers.Provider{
		{Name: "duplicate", BaseURL: "http://first.example/v1"},
		{Name: "duplicate", BaseURL: "http://second.example/v1"},
	}}, http.DefaultClient, discardLogger())

	err := handler.Refresh(context.Background())
	if err == nil || !strings.Contains(err.Error(), `duplicate provider name "duplicate"`) {
		t.Fatalf("got error %v, want duplicate provider name error", err)
	}
}

func TestModelsHandlerRefreshesProviderFiles(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"new-model"}]}`))
	}))
	defer upstream.Close()

	root := t.TempDir()
	handler := NewModelsHandler(connectedProviders{root: root}, upstream.Client(), slog.New(slog.NewTextHandler(io.Discard, nil)))

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if response.Code != http.StatusOK || response.Body.String() != "{\"object\":\"list\",\"data\":[]}\n" {
		t.Fatalf("got status %d body %s before provider was added, want empty model list", response.Code, response.Body.String())
	}

	writeProvider(t, root, "new-provider", "new-provider", upstream.URL+"/v1")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"new-provider/new-model"`) {
		t.Fatalf("got status %d body %s after provider was added", response.Code, response.Body.String())
	}
}

func TestModelsHandlerReturnsEmptyListWithoutAvailableProviders(t *testing.T) {
	handler := NewModelsHandler(connectedProviders{root: t.TempDir()}, http.DefaultClient, slog.New(slog.NewTextHandler(io.Discard, nil)))

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", response.Code)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("got content type %q", got)
	}
	if response.Body.String() != "{\"object\":\"list\",\"data\":[]}\n" {
		t.Fatalf("got body %s, want empty model list", response.Body.String())
	}
}

func TestModelsHandlerPreservesSnapshotWhenRefreshFails(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"ready"}]}`))
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"id":"completion"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	lister := &fakeProviders{list: []providers.Provider{{Name: "provider", BaseURL: upstream.URL + "/v1"}}}
	handler := NewModelsHandler(lister, upstream.Client(), discardLogger())
	if err := handler.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	lister.err = errors.New("provider inventory unavailable")
	if err := handler.Refresh(context.Background()); err == nil {
		t.Fatal("refresh succeeded, want error")
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(
		response,
		httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"provider/ready"}`)),
	)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d body %s, want 200", response.Code, response.Body.String())
	}
}

func TestModelsHandlerRejectsOtherMethodsAndPaths(t *testing.T) {
	handler := NewModelsHandler(connectedProviders{root: t.TempDir()}, http.DefaultClient, slog.New(slog.NewTextHandler(io.Discard, nil)))

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/models", nil))
	if response.Code != http.StatusMethodNotAllowed || response.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("POST returned status %d and Allow %q", response.Code, response.Header().Get("Allow"))
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("unknown path returned status %d", response.Code)
	}
}

func TestModelsHandlerCORSPreflight(t *testing.T) {
	handler := NewModelsHandler(connectedProviders{root: t.TempDir()}, http.DefaultClient, discardLogger())
	request := httptest.NewRequest(http.MethodOptions, "/v1/chat/completions", nil)
	request.Header.Set("Origin", "https://client.example")
	request.Header.Set("Access-Control-Request-Method", http.MethodPost)
	request.Header.Set("Access-Control-Request-Headers", "Authorization, Content-Type")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("preflight returned status %d body %s", response.Code, response.Body.String())
	}
	assertPermissiveCORS(t, response.Header())
}

func assertPermissiveCORS(t *testing.T, header http.Header) {
	t.Helper()
	for _, name := range []string{
		"Access-Control-Allow-Origin",
		"Access-Control-Allow-Methods",
		"Access-Control-Expose-Headers",
	} {
		if got := header.Values(name); len(got) != 1 || got[0] != "*" {
			t.Errorf("%s = %q, want one * value", name, got)
		}
	}
	if got := header.Values("Access-Control-Allow-Headers"); len(got) != 1 || got[0] != "*, Authorization" {
		t.Errorf("Access-Control-Allow-Headers = %q, want one \"*, Authorization\" value", got)
	}
	if got := header.Get("Access-Control-Allow-Credentials"); got != "" {
		t.Errorf("Access-Control-Allow-Credentials = %q, want empty", got)
	}
}

func writeProvider(t *testing.T, root, directory, name, baseURL string) {
	t.Helper()
	providerDirectory := filepath.Join(root, directory)
	if err := os.Mkdir(providerDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	contents := "SNAP_NAME=" + name + "\nOPENAI_BASE_URL=" + baseURL + "\n"
	if err := os.WriteFile(filepath.Join(providerDirectory, "provider.env"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

type fakeProviders struct {
	providers.Service
	list  []providers.Provider
	err   error
	calls atomic.Int32
}

func (f *fakeProviders) List(context.Context) ([]providers.Provider, error) {
	f.calls.Add(1)
	return f.list, f.err
}

type connectedProviders struct {
	providers.Service
	root string
}

func (c connectedProviders) List(context.Context) ([]providers.Provider, error) {
	list, _, err := providers.ConnectedSnapProviders(c.root)
	for i := range list {
		list[i].State = providers.StateEnabled
	}
	return list, err
}

func TestProxyFollowsProviderEnabledSettingOnRefresh(t *testing.T) {
	var chatRequests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			chatRequests.Add(1)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "model"}}})
	}))
	defer upstream.Close()

	root := t.TempDir()
	writeProvider(t, root, "mount", "gemma4", upstream.URL+"/v1")
	client, _ := snapd.NewFakeServer(t, map[string]string{"gemma4": snapd.SnapStatusActive})
	storage := &storage.Storage{Path: filepath.Join(t.TempDir(), "storage.json")}
	service := providers.NewService(snapcatalog.WriteFakeCatalog(t, `[]`), client, root, storage)
	handler := NewModelsHandler(service, upstream.Client(), discardLogger())

	listModels := func() []string {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("got status %d: %s", response.Code, response.Body.String())
		}
		var got modelsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(got.Data))
		for i, model := range got.Data {
			ids[i] = model.ID
		}
		return ids
	}
	chat := func() int {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gemma4/model"}`))
		request.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(response, request)
		return response.Code
	}

	if got := listModels(); len(got) != 1 || got[0] != "gemma4/model" {
		t.Fatalf("enabled provider models = %v, want [gemma4/model]", got)
	}
	if code := chat(); code != http.StatusOK {
		t.Fatalf("chat status = %d, want 200", code)
	}

	if _, err := storage.SetProviderEnabled("gemma4", false); err != nil {
		t.Fatal(err)
	}
	if got := listModels(); len(got) != 0 {
		t.Fatalf("disabled provider models = %v, want none", got)
	}
	if code := chat(); code != http.StatusNotFound {
		t.Fatalf("chat status = %d, want 404", code)
	}
	if chatRequests.Load() != 1 {
		t.Fatalf("upstream received %d chat requests, want 1", chatRequests.Load())
	}

	if _, err := storage.SetProviderEnabled("gemma4", true); err != nil {
		t.Fatal(err)
	}
	if got := listModels(); len(got) != 1 {
		t.Fatalf("re-enabled provider models = %v, want one", got)
	}
	if code := chat(); code != http.StatusOK {
		t.Fatalf("chat status = %d, want 200", code)
	}
}
