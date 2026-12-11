package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// The file path is expanded against the snap environment when read or written.
const (
	filePathEnvVar  = "INFERENCE_STORAGE_FILE"
	defaultFilePath = "$SNAP_DATA/storage.json"
)

type fileStorage struct {
	path string
}

func newFileStorage(path string) *fileStorage {
	return &fileStorage{path: path}
}

func getStorageFilePath() string {
	customFilePath := os.Getenv(filePathEnvVar)
	if customFilePath != "" {
		return os.ExpandEnv(customFilePath)
	}
	return os.ExpandEnv(defaultFilePath)
}

func (s *fileStorage) GetProvider(name string) (Provider, error) {
	doc, err := s.read()
	if err != nil {
		return Provider{}, fmt.Errorf("reading storage: %w", err)
	}
	provider, exists := doc.Providers[name]
	if !exists {
		return Provider{}, fmt.Errorf("provider %s %w", name, ErrProviderNotFound)
	}
	return provider, nil
}

func (s *fileStorage) GetProviders() (map[string]Provider, error) {
	doc, err := s.read()
	if err != nil {
		return nil, fmt.Errorf("reading storage: %w", err)
	}
	return doc.Providers, nil
}

func (s *fileStorage) ProviderExists(name string) (bool, error) {
	providers, err := s.GetProviders()
	if err != nil {
		return false, err
	}
	_, exists := providers[name]
	return exists, nil
}

func (s *fileStorage) AddProvider(name string, provider Provider) error {
	doc, unlock, err := s.readLocked()
	if err != nil {
		return fmt.Errorf("reading storage: %w", err)
	}
	defer unlock()

	if err := doc.addProvider(name, provider); err != nil {
		return fmt.Errorf("adding provider %s: %w", name, err)
	}
	if err := s.write(doc); err != nil {
		return fmt.Errorf("writing storage: %w", err)
	}
	return nil
}

func (s *fileStorage) AddMissingProviders(names ...string) error {
	doc, unlock, err := s.readLocked()
	if err != nil {
		return fmt.Errorf("reading storage: %w", err)
	}
	defer unlock()

	changed := false
	for _, name := range names {
		err := doc.addProvider(name, Provider{Enabled: true})
		if errors.Is(err, ErrProviderAlreadyExists) {
			continue
		}
		if err != nil {
			return fmt.Errorf("adding provider %s: %w", name, err)
		}
		changed = true
	}

	if changed {
		if err := s.write(doc); err != nil {
			return fmt.Errorf("writing storage: %w", err)
		}
	}
	return nil
}

func (s *fileStorage) EnableProvider(name string) (changed bool, err error) {
	return s.setProviderState(name, true)
}

func (s *fileStorage) DisableProvider(name string) (changed bool, err error) {
	return s.setProviderState(name, false)
}

// setProviderState treats a provider missing from the storage as enabled.
func (s *fileStorage) setProviderState(name string, enabled bool) (changed bool, err error) {
	if err := validateProviderName(name); err != nil {
		return false, err
	}
	doc, unlock, err := s.readLocked()
	if err != nil {
		return false, err
	}
	defer unlock()

	provider, exists := doc.Providers[name]
	if !exists {
		provider.Enabled = true
	}
	changed = provider.Enabled != enabled
	if exists && !changed {
		return false, nil
	}
	if doc.Providers == nil {
		doc.Providers = make(map[string]Provider)
	}
	doc.Providers[name] = Provider{Enabled: enabled}
	if err := s.write(doc); err != nil {
		return false, err
	}
	return changed, nil
}

func (s *fileStorage) RemoveProvider(name string) error {
	doc, unlock, err := s.readLocked()
	if err != nil {
		return err
	}
	defer unlock()

	if _, exists := doc.Providers[name]; !exists {
		return fmt.Errorf("provider %s %w", name, ErrProviderNotFound)
	}
	delete(doc.Providers, name)
	if err := s.write(doc); err != nil {
		return fmt.Errorf("writing storage: %w", err)
	}
	return nil
}

func (s *fileStorage) read() (*Document, error) {
	path := os.ExpandEnv(s.path)

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		doc := newDocument()
		return &doc, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading storage %s: %w", path, err)
	}
	var doc Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing storage %s: %w", path, err)
	}
	return &doc, nil
}

func (s *fileStorage) write(doc *Document) error {
	path := os.ExpandEnv(s.path)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding storage: %w", err)
	}
	data = append(data, '\n')
	if err := replaceFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing storage %s: %w", path, err)
	}
	return nil
}

func (s *fileStorage) lock() (func(), error) {
	path := os.ExpandEnv(s.path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	lockFile, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err != nil {
		_ = lockFile.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}, nil
}

// readLocked returns the document and a function releasing the lock held until it is called.
func (s *fileStorage) readLocked() (*Document, func(), error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, nil, fmt.Errorf("locking storage: %w", err)
	}
	doc, err := s.read()
	if err != nil {
		unlock()
		return nil, nil, fmt.Errorf("reading storage: %w", err)
	}
	return doc, unlock, nil
}

func replaceFile(path string, data []byte, mode os.FileMode) (err error) {
	tempFile, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tempPath := tempFile.Name()
	defer func() {
		if removeErr := os.Remove(tempPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing temporary storage file: %w", removeErr))
		}
	}()

	if err := tempFile.Chmod(mode); err != nil {
		_ = tempFile.Close()
		return err
	}
	if _, err := tempFile.Write(data); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}
