// Package storage persists provider settings.
package storage

import (
	"errors"
	"fmt"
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

type documentStorage struct {
	file file
}

// New returns a Storage backed by the default file path.
func New() Storage {
	return NewWithPath(filePath())
}

func NewWithPath(path string) Storage {
	return &documentStorage{file: newDiskFile(path)}
}

func (s *documentStorage) GetProviders() (map[string]Provider, error) {
	doc, err := s.file.read()
	if err != nil {
		return nil, fmt.Errorf("reading storage: %w", err)
	}
	return doc.Providers, nil
}

func (s *documentStorage) ProviderExists(name string) (bool, error) {
	providers, err := s.GetProviders()
	if err != nil {
		return false, err
	}
	_, exists := providers[name]
	return exists, nil
}

func (s *documentStorage) AddMissingProviders(names []string) error {
	doc, unlock, err := s.file.readLocked()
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
		if err := s.file.write(doc); err != nil {
			return fmt.Errorf("writing storage: %w", err)
		}
	}
	return nil
}

func (s *documentStorage) EnableProvider(name string) (changed bool, err error) {
	return s.setProviderState(name, true)
}

func (s *documentStorage) DisableProvider(name string) (changed bool, err error) {
	return s.setProviderState(name, false)
}

// setProviderState treats a provider missing from the storage as enabled.
func (s *documentStorage) setProviderState(name string, enabled bool) (changed bool, err error) {
	if err := validateProviderName(name); err != nil {
		return false, err
	}
	doc, unlock, err := s.file.readLocked()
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
	if err := s.file.write(doc); err != nil {
		return false, err
	}
	return changed, nil
}

func (s *documentStorage) RemoveProvider(name string) error {
	doc, unlock, err := s.file.readLocked()
	if err != nil {
		return err
	}
	defer unlock()

	if _, exists := doc.Providers[name]; !exists {
		return fmt.Errorf("provider %s %w", name, ErrProviderNotFound)
	}
	delete(doc.Providers, name)
	if err := s.file.write(doc); err != nil {
		return fmt.Errorf("writing storage: %w", err)
	}
	return nil
}
