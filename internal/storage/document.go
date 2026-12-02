package storage

import (
	"errors"
	"fmt"
	"strings"
)

type Document struct {
	Providers map[string]Provider `json:"providers"`
}

type Provider struct {
	Enabled bool `json:"enabled"`
}

func newDocument() Document {
	return Document{
		Providers: make(map[string]Provider),
	}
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
