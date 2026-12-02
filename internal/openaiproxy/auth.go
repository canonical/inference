package openaiproxy

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
)

type TokenSource interface {
	Token() (string, error)
}

func (h *ProxyHandler) RequireToken(source TokenSource) {
	h.tokens = source
}

func (h *ProxyHandler) handleAuth(w http.ResponseWriter, r *http.Request, logger *slog.Logger) bool {
	if h.tokens == nil {
		return false
	}
	expected, err := h.tokens.Token()
	if err != nil {
		logger.Error("rejecting request", "reason", "API token is unavailable", "error", err)
		writeError(w, http.StatusServiceUnavailable, "Authentication is not available.", "service_unavailable")
		return true
	}
	provided, ok := bearerToken(r)
	if !ok || !tokensEqual(provided, expected) {
		logger.Warn("rejecting request", "reason", "missing or invalid API token")
		w.Header().Set("WWW-Authenticate", `Bearer realm="inference"`)
		writeError(w, http.StatusUnauthorized, "Missing or invalid API key.", "invalid_request_error")
		return true
	}
	return false
}

func bearerToken(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, token, found := strings.Cut(values[0], " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func tokensEqual(a, b string) bool {
	// A plain == stops at the first differing byte, so response time could leak how much
	// of a guessed token is correct. ConstantTimeCompare avoids that, but returns early
	// when lengths differ, leaking the token length. Hashing both sides to a fixed size
	// first removes that shortcut.
	hashA, hashB := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(hashA[:], hashB[:]) == 1
}
