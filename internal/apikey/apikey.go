package apikey

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	PathEnvVar = "API_KEY_FILE"
	fileName   = "api-key"
	prefix     = "sk-"
	keyBytes   = 32
)

var ErrNotFound = errors.New("API key has not been generated yet")

func DefaultPath() string {
	if path := os.Getenv(PathEnvVar); path != "" {
		return path
	}
	if common := os.Getenv("SNAP_COMMON"); common != "" {
		return filepath.Join(common, fileName)
	}
	return ""
}

func generate() (string, error) {
	raw := make([]byte, keyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating API key: %w", err)
	}
	return prefix + hex.EncodeToString(raw), nil
}

func Read(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("reading API key: %w", err)
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return "", fmt.Errorf("API key file %s is empty", path)
	}
	return key, nil
}

// Ensure returns the key in path, creating one if the file does not exist.
// The daemon is the only process that ever writes this file, so no
// concurrency protection is needed.
func Ensure(path string) (string, error) {
	key, err := Read(path)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	key, err = generate()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("creating API key directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(key+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("writing API key: %w", err)
	}
	return key, nil
}
