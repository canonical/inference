package openaiproxy

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/canonical/inference/internal/providers"
)

func TestModelsHandlerCORSPreflight(t *testing.T) {
	for _, policy := range []struct {
		name           string
		origin         string
		allowedOrigins []string
		allowed        bool
	}{
		{name: "default localhost", origin: "http://localhost:3000", allowedOrigins: defaultOrigins, allowed: true},
		{name: "external rejected", origin: "https://client.example"},
		{name: "configured", origin: "https://client.example", allowedOrigins: []string{"https://client.example"}, allowed: true},
	} {
		t.Run(policy.name, func(t *testing.T) {
			for _, method := range []string{http.MethodGet, http.MethodPost} {
				for _, test := range []struct {
					name    string
					headers []string
				}{
					{name: "no headers"},
					{name: "empty header list", headers: []string{""}},
					{name: "authorization", headers: []string{"Authorization"}},
					{name: "standard", headers: []string{"Authorization, Content-Type"}},
					{name: "mixed case", headers: []string{"content-type, AUTHORIZATION"}},
					{name: "OpenAI SDK", headers: []string{"authorization, content-type, x-stainless-lang, x-stainless-package-version, x-stainless-os, x-stainless-arch, x-stainless-runtime, x-stainless-runtime-version, x-stainless-retry-count, x-stainless-timeout, x-stainless-helper-method, openai-organization, openai-project"}},
					{name: "custom headers", headers: []string{"X-Custom, OpenAI-Beta"}},
					{name: "multiple header lines", headers: []string{"Authorization, Content-Type", "X-Stainless-Lang, X-Custom"}},
					{name: "token punctuation", headers: []string{"X-!#$%&'*+-.^_`|~0123456789"}},
				} {
					t.Run(method+"/"+test.name, func(t *testing.T) {
						lister := &fakeProviders{}
						handler := NewModelsHandler(lister, http.DefaultClient, discardLogger(), policy.allowedOrigins)
						request := httptest.NewRequest(http.MethodOptions, "/v1/chat/completions", nil)
						request.Header.Set("Origin", policy.origin)
						request.Header.Set("Access-Control-Request-Method", method)
						request.Header["Access-Control-Request-Headers"] = test.headers
						response := httptest.NewRecorder()

						handler.ServeHTTP(response, request)

						if lister.calls.Load() != 0 {
							t.Fatal("preflight refreshed provider inventory")
						}
						if !policy.allowed {
							if response.Code != http.StatusForbidden {
								t.Fatalf("status = %d, want 403: %s", response.Code, response.Body.String())
							}
							assertNoCORS(t, response.Header())
							return
						}
						if response.Code != http.StatusNoContent {
							t.Fatalf("preflight returned status %d body %s", response.Code, response.Body.String())
						}
						assertCORS(t, response.Header(), policy.origin)
						wantHeaders := "Authorization, Content-Type"
						if len(test.headers) > 0 {
							wantHeaders = strings.Join(test.headers, ", ")
						}
						if got := response.Header().Get("Access-Control-Allow-Headers"); got != wantHeaders {
							t.Errorf("Access-Control-Allow-Headers = %q, want %q", got, wantHeaders)
						}
						if got := strings.Join(response.Header().Values("Vary"), ", "); got != "Origin, Sec-Fetch-Site, Access-Control-Request-Headers" {
							t.Errorf("Vary = %q, want Origin, Sec-Fetch-Site, Access-Control-Request-Headers", got)
						}
					})
				}
			}
		})
	}
}

func TestModelsHandlerOriginlessRequests(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"native-model"}]}`))
	}))
	defer upstream.Close()

	for _, test := range []struct {
		name      string
		fetchSite string
		origin    string
		allowed   bool
	}{
		{name: "curl", allowed: true},
		{name: "same origin", fetchSite: "same-origin", allowed: true},
		{name: "same site", fetchSite: "same-site", allowed: true},
		{name: "direct navigation", fetchSite: "none", allowed: true},
		{name: "cross site", fetchSite: "cross-site"},
		{name: "loopback origin with cross-site metadata", fetchSite: "cross-site", origin: "http://localhost:3000", allowed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstreamCalls.Store(0)
			lister := &fakeProviders{list: []providers.Provider{{Name: "provider", BaseURL: upstream.URL + "/v1"}}}
			var logs strings.Builder
			handler := NewModelsHandler(lister, upstream.Client(), slog.New(slog.NewTextHandler(&logs, nil)), defaultOrigins)
			request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
			if test.fetchSite != "" {
				request.Header.Set("Sec-Fetch-Site", test.fetchSite)
			}
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if test.origin == "" {
				assertNoCORS(t, response.Header())
			} else {
				assertCORS(t, response.Header(), test.origin)
			}
			if test.allowed {
				if response.Code != http.StatusOK || lister.calls.Load() != 1 || upstreamCalls.Load() != 1 {
					t.Fatalf("status = %d, inventory calls = %d, upstream calls = %d; want 200, 1, 1", response.Code, lister.calls.Load(), upstreamCalls.Load())
				}
				return
			}
			if response.Code != http.StatusForbidden || lister.calls.Load() != 0 || upstreamCalls.Load() != 0 {
				t.Fatalf("status = %d, inventory calls = %d, upstream calls = %d; want 403, 0, 0", response.Code, lister.calls.Load(), upstreamCalls.Load())
			}
			var body errorResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Message != "Cross-site requests without an origin are not allowed." || body.Error.Type != "invalid_request_error" {
				t.Errorf("unexpected error: %+v", body.Error)
			}
			if !strings.Contains(logs.String(), `reason="cross-site request without an origin"`) {
				t.Errorf("missing rejection reason in logs: %s", logs.String())
			}
		})
	}
}

func assertCORS(t *testing.T, header http.Header, origin string) {
	t.Helper()
	for name, want := range map[string]string{
		"Access-Control-Allow-Origin":  origin,
		"Access-Control-Allow-Methods": "GET, POST",
	} {
		if got := header.Values(name); len(got) != 1 || got[0] != want {
			t.Errorf("%s = %q, want one %q value", name, got, want)
		}
	}
	if got := header.Get("Access-Control-Expose-Headers"); got != "" {
		t.Errorf("Access-Control-Expose-Headers = %q, want empty", got)
	}
	if got := header.Get("Access-Control-Allow-Credentials"); got != "" {
		t.Errorf("Access-Control-Allow-Credentials = %q, want empty", got)
	}
	if got := header.Get("Vary"); got != "Origin, Sec-Fetch-Site" {
		t.Errorf("Vary = %q, want Origin, Sec-Fetch-Site", got)
	}
}

func TestModelsHandlerOriginPolicy(t *testing.T) {
	for _, test := range []struct {
		origin string
		allow  bool
	}{
		{origin: "", allow: true},
		{origin: "http://localhost", allow: true},
		{origin: "https://LOCALHOST:443", allow: true},
		{origin: "http://localhost:3000", allow: true},
		{origin: "http://localhost."},
		{origin: "http://app.localhost", allow: true},
		{origin: "https://ui.app.LOCALHOST.:3000"},
		{origin: "http://127.0.0.1:8080", allow: true},
		{origin: "https://127.42.0.1:65535"},
		{origin: "http://[::1]", allow: true},
		{origin: "https://[::1]:3000", allow: true},
		{origin: "http://127.0.0.1.evil.example"},
		{origin: "http://127.1.2.3"},
		{origin: "https://client.example"},
		{origin: "http://localhost.evil.example"},
		{origin: "http://app.localhost.evil.example"},
		{origin: "http://evil-localhost"},
		{origin: "http://.localhost"},
		{origin: "http://192.168.1.1"},
		{origin: "http://0.0.0.0"},
		{origin: "http://[::]"},
		{origin: "http://[::2]"},
		{origin: "http://[::1%25lo]"},
		{origin: "http://[::2%25lo]"},
		{origin: "null"},
		{origin: "localhost"},
		{origin: "//localhost"},
		{origin: "ftp://localhost", allow: true},
		{origin: "ws://127.0.0.1:3000", allow: true},
		{origin: "wss://[::1]:3000", allow: true},
		{origin: "custom://localhost", allow: true},
		{origin: "//client.example"},
		{origin: "ftp://client.example"},
		{origin: "ws://192.168.1.1"},
		{origin: "wss://[::2]"},
		{origin: "custom://client.example"},
		{origin: "http://user@localhost"},
		{origin: "http://localhost/"},
		{origin: "http://localhost/path"},
		{origin: "http://localhost?"},
		{origin: "http://localhost?query=value"},
		{origin: "http://localhost#"},
		{origin: "http://localhost#fragment"},
		{origin: "http://localhost@client.example"},
		{origin: "http://client.example/localhost"},
		{origin: "http://client.example?host=localhost"},
		{origin: "http://client.example#localhost"},
		{origin: "http://localhost:"},
		{origin: "http://localhost:invalid"},
		{origin: "http://localhost:65536", allow: true},
		{origin: "http://localhost:-1"},
		{origin: "http://[localhost]"},
		{origin: "http://::1:3000"},
		{origin: "http://localhost https://client.example"},
	} {
		t.Run(test.origin, func(t *testing.T) {
			var upstreamCalls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				upstreamCalls.Add(1)
				w.Header().Set("Access-Control-Allow-Origin", "*")
				w.Header().Set("Access-Control-Expose-Headers", "*")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				_, _ = w.Write([]byte(`{"data":[{"id":"native-model"}]}`))
			}))
			defer upstream.Close()
			handler := NewModelsHandler(&fakeProviders{list: []providers.Provider{{Name: "provider", BaseURL: upstream.URL + "/v1"}}}, upstream.Client(), discardLogger(), defaultOrigins)

			if err := handler.Refresh(context.Background()); err != nil {
				t.Fatal(err)
			}
			upstreamCalls.Store(0)

			for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodOptions} {
				path := "/v1/models"
				if method != http.MethodGet {
					path = "/v1/chat/completions"
				}
				request := httptest.NewRequest(method, path, strings.NewReader(`{"model":"provider/native-model"}`))
				if test.origin != "" {
					request.Header.Set("Origin", test.origin)
				}
				if method == http.MethodOptions {
					request.Header.Set("Access-Control-Request-Method", http.MethodPost)
				}
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				wantStatus := http.StatusOK
				if !test.allow {
					wantStatus = http.StatusForbidden
				} else if method == http.MethodOptions && test.origin != "" {
					wantStatus = http.StatusNoContent
				}
				if response.Code != wantStatus {
					t.Fatalf("%s status = %d, want %d: %s", method, response.Code, wantStatus, response.Body.String())
				}
				if test.allow && test.origin != "" {
					assertCORS(t, response.Header(), test.origin)
				} else {
					assertNoCORS(t, response.Header())
				}
			}
			if !test.allow && upstreamCalls.Load() != 0 {
				t.Errorf("rejected origin reached upstream %d times", upstreamCalls.Load())
			}
			if test.allow && upstreamCalls.Load() == 0 {
				t.Error("allowed requests did not reach upstream")
			}
		})
	}
}

func TestModelsHandlerRejectsInvalidCORSRequests(t *testing.T) {
	for name, allowedOrigins := range map[string][]string{
		"default":    defaultOrigins,
		"configured": append([]string{"https://client.example"}, defaultOrigins...),
	} {
		t.Run(name, func(t *testing.T) {
			for _, test := range []struct {
				name    string
				origins []string
				methods []string
			}{
				{name: "duplicate origins", origins: []string{"http://localhost", "http://localhost"}, methods: []string{http.MethodGet}},
				{name: "disallowed method", origins: []string{"http://localhost"}, methods: []string{http.MethodDelete}},
				{name: "duplicate methods", origins: []string{"http://localhost"}, methods: []string{http.MethodGet, http.MethodPost}},
			} {
				t.Run(test.name, func(t *testing.T) {
					lister := &fakeProviders{}
					handler := NewModelsHandler(lister, http.DefaultClient, discardLogger(), allowedOrigins)

					request := httptest.NewRequest(http.MethodOptions, "/v1/models", nil)
					request.Header["Origin"] = test.origins
					request.Header["Access-Control-Request-Method"] = test.methods
					response := httptest.NewRecorder()
					handler.ServeHTTP(response, request)
					if response.Code != http.StatusForbidden {
						t.Fatalf("status = %d, want 403: %s", response.Code, response.Body.String())
					}
					assertNoCORS(t, response.Header())
					if lister.calls.Load() != 0 {
						t.Error("rejected request refreshed provider inventory")
					}
				})
			}
		})
	}
}

func TestModelsHandlerAllowedOrigins(t *testing.T) {
	handler := NewModelsHandler(&fakeProviders{}, http.DefaultClient, discardLogger(), ParseAllowedOrigins("localhost, https://client.example, https://*.apps.example ,app.example,,*.local.example"))
	for _, test := range []struct {
		origin string
		allow  bool
	}{
		{origin: "http://localhost:3000", allow: true},
		{origin: "https://client.example", allow: true},
		{origin: "https://CLIENT.example", allow: true},
		{origin: "https://client.example:8443"},
		{origin: "http://client.example"},
		{origin: "https://sub.client.example"},
		{origin: "https://a.apps.example", allow: true},
		{origin: "https://a.b.apps.example", allow: true},
		{origin: "https://apps.example"},
		{origin: "http://a.apps.example"},
		{origin: "https://evil.example/.apps.example"},
		{origin: "https://evil.example@x.apps.example"},
		{origin: "http://app.example", allow: true},
		{origin: "https://app.example:8443", allow: true},
		{origin: "https://x.app.example"},
		{origin: "https://x.local.example:3000", allow: true},
		{origin: "https://client.example.evil.test"},
		{origin: "null"},
	} {
		t.Run(test.origin, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
			request.Header.Set("Origin", test.origin)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if test.allow {
				if response.Code == http.StatusForbidden {
					t.Fatalf("origin rejected: %s", response.Body.String())
				}
				assertCORS(t, response.Header(), test.origin)
			} else if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", response.Code)
			}
		})
	}
}

func TestModelsHandlerEmptyAllowedOriginsRejectsLocalhost(t *testing.T) {
	handler := NewModelsHandler(&fakeProviders{}, http.DefaultClient, discardLogger(), nil)
	request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	request.Header.Set("Origin", "http://localhost:3000")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", response.Code)
	}
	assertNoCORS(t, response.Header())
}

func TestParseAllowedOrigins(t *testing.T) {
	if got := ParseAllowedOrigins(" , "); len(got) != 0 {
		t.Fatalf("got %q, want none", got)
	}
	if got := ParseAllowedOrigins(""); len(got) != 0 {
		t.Fatalf("got %q, want none", got)
	}
}

func TestModelsHandlerOriginErrorMessages(t *testing.T) {
	for _, test := range []struct {
		name    string
		origins []string
		message string
		reason  string
	}{
		{
			name:    "empty origin",
			origins: []string{""},
			message: "Origin is not allowed.",
			reason:  "origin not allowed",
		},
		{
			name:    "multiple origins",
			origins: []string{"http://localhost", "https://client.example"},
			message: "Multiple request origins are not allowed.",
			reason:  "multiple origins are not allowed",
		},
		{
			name:    "non-loopback origin",
			origins: []string{"https://client.example"},
			message: "Origin is not allowed.",
			reason:  "origin not allowed",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var logs strings.Builder
			handler := NewModelsHandler(nil, http.DefaultClient, slog.New(slog.NewJSONHandler(&logs, nil)), defaultOrigins)
			request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
			request.Header["Origin"] = test.origins
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", response.Code)
			}
			var body errorResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Message != test.message || body.Error.Type != "invalid_request_error" {
				t.Errorf("error = %+v, want message %q and type invalid_request_error", body.Error, test.message)
			}
			var entry struct {
				Reason string  `json:"reason"`
				Origin *string `json:"origin"`
			}
			if err := json.Unmarshal([]byte(logs.String()), &entry); err != nil {
				t.Fatal(err)
			}
			if entry.Reason != test.reason {
				t.Errorf("log reason = %q, want %q", entry.Reason, test.reason)
			}
			if len(test.origins) == 1 {
				if entry.Origin == nil || *entry.Origin != test.origins[0] {
					t.Errorf("logs = %q, want origin %q", logs.String(), test.origins[0])
				}
			} else if entry.Origin != nil {
				t.Errorf("log origin = %q, want no origin field", *entry.Origin)
			}
			assertNoCORS(t, response.Header())
		})
	}
}

func TestModelsHandlerRejectsExternalWebSocketOrigin(t *testing.T) {
	lister := &fakeProviders{}
	handler := NewModelsHandler(lister, http.DefaultClient, discardLogger(), defaultOrigins)

	for _, method := range []string{http.MethodGet, http.MethodOptions} {
		request := httptest.NewRequest(method, "/v1/realtime?model=provider/native-model", nil)
		request.Header.Set("Origin", "https://client.example")
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", "websocket")
		if method == http.MethodOptions {
			request.Header.Set("Access-Control-Request-Method", http.MethodGet)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("%s status = %d, want 403", method, response.Code)
		}
		assertNoCORS(t, response.Header())
	}
	if lister.calls.Load() != 0 {
		t.Error("rejected WebSocket request refreshed provider inventory")
	}
}

func assertNoCORS(t *testing.T, header http.Header) {
	t.Helper()
	for name := range header {
		if strings.HasPrefix(strings.ToLower(name), "access-control-") {
			t.Errorf("unexpected CORS header %s = %q", name, header.Values(name))
		}
	}
	if got := header.Get("Vary"); got != "Origin, Sec-Fetch-Site" {
		t.Errorf("Vary = %q, want Origin, Sec-Fetch-Site", got)
	}
}
