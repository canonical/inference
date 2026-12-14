// Package storage persists provider settings.
package storage

import "errors"

var ErrProviderNotFound = errors.New("does not exist")
var ErrProviderAlreadyExists = errors.New("already exists")

type Provider struct {
	Name    string
	Enabled bool
}

type Storage interface {
	GetProvider(name string) (Provider, error)
	GetProviders() ([]Provider, error)
	ProviderExists(name string) (bool, error)
	AddProvider(provider Provider) error
	AddProviders(providers []Provider, ignoreDuplicates bool) error
	EnableProvider(name string) (changed bool, err error)
	DisableProvider(name string) (changed bool, err error)
	RemoveProvider(name string) error
}

func NewWithPath(path string) Storage {
	return newFileStorage(path)
}
