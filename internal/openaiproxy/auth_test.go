package openaiproxy

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/canonical/inference/internal/providers"
)

type staticToken struct {
	token string
	err   error
}

func (s staticToken) Token() (string, error) { return s.token, s.err }

func TestHandlerRequiresBearerToken(t *testing.T) {
	handler := NewProxyHandler(&fakeProviders{list: []providers.Provider{}}, nil, discardLogger(), []string{"localhost"})
	handler.RequireToken(staticToken{token: "sk-secret"})

	tests := []struct {
		name   string
		method string
		header []string
		origin string
		want   int
	}{
		{name: "no header", method: http.MethodGet, want: http.StatusUnauthorized},
		{name: "wrong token", method: http.MethodGet, header: []string{"Bearer nope"}, want: http.StatusUnauthorized},
		{name: "basic scheme", method: http.MethodGet, header: []string{"Basic sk-secret"}, want: http.StatusUnauthorized},
		{name: "duplicate headers", method: http.MethodGet, header: []string{"Bearer sk-secret", "Bearer sk-secret"}, want: http.StatusUnauthorized},
		{name: "valid", method: http.MethodGet, header: []string{"Bearer sk-secret"}, want: http.StatusOK},
		{name: "lowercase scheme", method: http.MethodGet, header: []string{"bearer sk-secret"}, want: http.StatusOK},
		{name: "unauthenticated preflight", method: http.MethodOptions, origin: "http://localhost:3000", want: http.StatusNoContent},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, "/v1/models", nil)
			for _, value := range test.header {
				request.Header.Add("Authorization", value)
			}
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
				request.Header.Set("Access-Control-Request-Method", http.MethodGet)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("got status %d, want %d: %s", response.Code, test.want, response.Body.String())
			}
			if test.want == http.StatusUnauthorized && response.Header().Get("WWW-Authenticate") == "" {
				t.Error("missing WWW-Authenticate header")
			}
		})
	}
}

func TestHandlerFailsClosedWithoutToken(t *testing.T) {
	handler := NewProxyHandler(&fakeProviders{}, nil, discardLogger(), []string{"localhost"})
	handler.RequireToken(staticToken{err: errors.New("boom")})

	request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	request.Header.Set("Authorization", "Bearer anything")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("got status %d, want 503", response.Code)
	}
}
