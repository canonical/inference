// Package storage persists provider settings.
package storage

import "errors"

var ErrProviderNotFound = errors.New("does not exist")
var ErrProviderAlreadyExists = errors.New("already exists")

type Storage interface {
	GetProvider(name string) (Provider, error)
	GetProviders() (map[string]Provider, error)
	ProviderExists(name string) (bool, error)
	AddProvider(name string, provider Provider) error
	AddMissingProviders(name ...string) error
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
