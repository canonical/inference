// Package storage persists provider settings.
package storage

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type Document struct {
	Providers map[string]Provider `json:"providers"`
}

type Provider struct {
	Enabled bool `json:"enabled"`
}

// The file path is expanded against the snap environment when read or written.
const (
	filePathEnvVar  = "INFERENCE_STORAGE_FILE"
	defaultFilePath = "$SNAP_DATA/storage.json"
)

var ErrProviderNotFound = errors.New("does not exist")
var ErrProviderAlreadyExists = errors.New("already exists")

type Storage interface {
	GetProviders() (map[string]Provider, error)
	ProviderExists(name string) (bool, error)
	AddMissingProviders(names []string) error
	EnableProvider(name string) (changed bool, err error)
	DisableProvider(name string) (changed bool, err error)
	RemoveProvider(name string) error
}

type fileStorage struct {
	path string
}

// New returns a Storage backed by the default file path.
func New() Storage {
	return NewWithPath(filePath())
}

func NewWithPath(path string) Storage {
	return &fileStorage{path: path}
}

func newDocument() Document {
	return Document{
		Providers: make(map[string]Provider),
	}
}

func filePath() string {
	customFilePath := os.Getenv(filePathEnvVar)
	if customFilePath != "" {
		return os.ExpandEnv(customFilePath)
	}
	return os.ExpandEnv(defaultFilePath)
}

func validateProviderName(name string) error {
	if name == "" {
		return errors.New("provider name cannot be empty")
	}
	if name == "." || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("invalid provider name %q", name)
	}
	return nil
}

func (s *fileStorage) GetProviders() (map[string]Provider, error) {
	doc, err := readDocument(s.path)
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

func (d *Document) addProvider(name string, provider Provider) error {
	if err := validateProviderName(name); err != nil {
		return err
	}

	if d.Providers == nil {
		d.Providers = make(map[string]Provider)
	}

	if _, exists := d.Providers[name]; exists {
		return fmt.Errorf("provider %s %w", name, ErrProviderAlreadyExists)
	}

	d.Providers[name] = provider
	return nil
}

func (s *fileStorage) AddMissingProviders(names []string) error {
	doc, unlock, err := readDocumentLocked(s.path)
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
		if err := writeDocument(s.path, doc); err != nil {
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
	doc, unlock, err := readDocumentLocked(s.path)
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
	if err := writeDocument(s.path, doc); err != nil {
		return false, err
	}
	return changed, nil
}

func (s *fileStorage) RemoveProvider(name string) error {
	doc, unlock, err := readDocumentLocked(s.path)
	if err != nil {
		return err
	}
	defer unlock()

	if _, exists := doc.Providers[name]; !exists {
		return fmt.Errorf("provider %s %w", name, ErrProviderNotFound)
	}
	delete(doc.Providers, name)
	if err := writeDocument(s.path, doc); err != nil {
		return fmt.Errorf("writing storage: %w", err)
	}
	return nil
}
