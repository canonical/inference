package storage

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

type document struct {
	Providers map[string]providerDTO `json:"providers"`
}

type providerDTO struct {
	Enabled bool `json:"enabled"`
}

func newDocument() document {
	return document{
		Providers: make(map[string]providerDTO),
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

func (d *document) addProvider(provider Provider) error {
	if err := validateProviderName(provider.Name); err != nil {
		return err
	}

	if d.Providers == nil {
		d.Providers = make(map[string]providerDTO)
	}

	if _, exists := d.Providers[provider.Name]; exists {
		return fmt.Errorf("provider %s %w", provider.Name, ErrProviderAlreadyExists)
	}

	d.Providers[provider.Name] = newProviderDTO(provider)
	return nil
}

func newProviderDTO(provider Provider) providerDTO {
	return providerDTO{
		Enabled: provider.Enabled,
	}
}

func (p providerDTO) toProvider(name string) Provider {
	return Provider{
		Name:    name,
		Enabled: p.Enabled,
	}
}

func (d *document) getProviders() []Provider {
	providers := make([]Provider, 0, len(d.Providers))
	for name, dto := range d.Providers {
		providers = append(providers, dto.toProvider(name))
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
	return providers
}
