// Package storage persists provider settings.
package storage

import "errors"

var ErrProviderNotFound = errors.New("does not exist")

type Storage interface {
	GetProviders() (map[string]Provider, error)
	ProviderExists(name string) (bool, error)
	UpsertProviders(updates []PartialProvider) error
	EnableProvider(name string) (changed bool, err error)
	DisableProvider(name string) (changed bool, err error)
	RemoveProvider(name string) error
}

// New returns a Storage backed by the default file path.
func New() Storage {
	return newFileStorage(getStorageFilePath())
}

func NewWithPath(path string) Storage {
	return newFileStorage(path)
}
