package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const (
	apiKeyPrefix   = "sk-" // commonly used prefix for OpenAI API keys
	apiKeyBytes    = 32
	apiKeyFileMode = 0o600
)

var errAPIKeyNotFound = errors.New("API key has not been generated yet")

func generateAPIKey() (string, error) {
	raw := make([]byte, apiKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating API key: %w", err)
	}
	return apiKeyPrefix + hex.EncodeToString(raw), nil
}

func readAPIKey(path string, logger *slog.Logger) (string, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", errAPIKeyNotFound
	}
	if err != nil {
		return "", fmt.Errorf("opening API key file: %w", err)
	}
	defer func() {
		_ = file.Close()
	}()

	data, err := io.ReadAll(file)
	if err != nil {
		return "", fmt.Errorf("reading API key: %w", err)
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return "", fmt.Errorf("API key file %s is empty", path)
	}

	if info, err := file.Stat(); err != nil {
		return "", fmt.Errorf("could not check permissions on API key file %q: %w", path, err)
	} else if mode := info.Mode().Perm(); mode&^apiKeyFileMode != 0 {
		logger.Warn("API key file permissions are too permissive; use the recommended mode or stricter",
			"key-path", path, "mode", fmt.Sprintf("%04o", mode), "recommended-mode", fmt.Sprintf("%04o", apiKeyFileMode))
	}

	return key, nil
}

func ensureAPIKey(path string, logger *slog.Logger) (string, error) {
	key, err := readAPIKey(path, logger)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, errAPIKeyNotFound) {
		return "", err
	}
	key, err = generateAPIKey()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("creating API key directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(key+"\n"), apiKeyFileMode); err != nil {
		return "", fmt.Errorf("writing API key: %w", err)
	}
	return key, nil
}
