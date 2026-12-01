package apitoken

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	PathEnvVar = "API_TOKEN_FILE"
	fileName   = "api-token"
	prefix     = "sk-"
	tokenBytes = 32
)

var ErrNotFound = errors.New("API token has not been generated yet")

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
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating API token: %w", err)
	}
	return prefix + hex.EncodeToString(raw), nil
}

func Read(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("reading API token: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", fmt.Errorf("API token file %s is empty", path)
	}
	return token, nil
}

func Ensure(path string) (string, error) {
	token, err := Read(path)
	if err == nil {
		return token, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	return Rotate(path)
}

func Rotate(path string) (string, error) {
	token, err := generate()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("creating API token directory: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".api-token-*")
	if err != nil {
		return "", fmt.Errorf("writing API token: %w", err)
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return "", fmt.Errorf("writing API token: %w", err)
	}
	if _, err := temp.WriteString(token + "\n"); err != nil {
		_ = temp.Close()
		return "", fmt.Errorf("writing API token: %w", err)
	}
	if err := temp.Close(); err != nil {
		return "", fmt.Errorf("writing API token: %w", err)
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return "", fmt.Errorf("writing API token: %w", err)
	}
	return token, nil
}

// FileSource reloads the token when the file changes, so rotation takes effect
// without restarting the daemon.
type FileSource struct {
	path string

	mu      sync.Mutex
	modTime time.Time
	size    int64
	token   string
}

func NewFileSource(path string) *FileSource {
	return &FileSource{path: path}
}

func (s *FileSource) Token() (string, error) {
	info, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("reading API token: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && info.ModTime().Equal(s.modTime) && info.Size() == s.size {
		return s.token, nil
	}
	token, err := Read(s.path)
	if err != nil {
		return "", err
	}
	s.token, s.modTime, s.size = token, info.ModTime(), info.Size()
	return token, nil
}
