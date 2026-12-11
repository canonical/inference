package openaiproxy

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
)

func (h *ProxyHandler) RequireAPIKey(key string) {
	h.apiKey = key
	h.apiKeyRequired = true
}

func (h *ProxyHandler) handleAuth(w http.ResponseWriter, r *http.Request, logger *slog.Logger) bool {
	if !h.apiKeyRequired {
		return false
	}
	provided, ok := bearerToken(r)
	if !ok || !keysEqual(provided, h.apiKey) {
		logger.Warn("rejecting request", "reason", "client did not send a valid API key")
		w.Header().Set("WWW-Authenticate", "Bearer")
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
	scheme, key, found := strings.Cut(values[0], " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	key = strings.TrimSpace(key)
	return key, key != ""
}

func keysEqual(a, b string) bool {
	// A plain == stops at the first differing byte, so response time could leak how much
	// of a guessed key is correct. ConstantTimeCompare avoids that, but returns early
	// when lengths differ, leaking the key length. Hashing both sides to a fixed size
	// first removes that shortcut.
	hashA, hashB := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(hashA[:], hashB[:]) == 1
}
