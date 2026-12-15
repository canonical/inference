package storage

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

type document struct {
	Providers map[string]providerDTO `json:"providers"`
}

type providerDTO struct {
	Enabled          bool    `json:"enabled"`
	SnapInstanceName *string `json:"snap_instance_name,omitempty"`
}

func (p providerDTO) merge(update PartialProvider) providerDTO {
	if update.Enabled != nil {
		p.Enabled = *update.Enabled
	}
	if update.SnapInstanceName != nil {
		p.SnapInstanceName = update.SnapInstanceName
	}
	return p
}

func (p PartialProvider) newProvider() providerDTO {
	return providerDTO{Enabled: true}.merge(p)
}

var nameCharacters = regexp.MustCompile(`^[a-z0-9.-]+$`)

func ValidateName(name string) error {
	if !nameCharacters.MatchString(name) {
		return fmt.Errorf("invalid name %q: allowed characters are lower case letters, numbers, dot and hyphen", name)
	}
	return validateProviderName(name)
}

func SnapName(snapInstanceName string) string {
	name, _, _ := strings.Cut(snapInstanceName, "_")
	return name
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

func (d *document) upsertProvider(update PartialProvider) (changed bool, err error) {
	if err := validateProviderName(update.Name); err != nil {
		return false, err
	}

	if d.Providers == nil {
		d.Providers = make(map[string]providerDTO)
	}

	existing, exists := d.Providers[update.Name]
	if !exists {
		d.Providers[update.Name] = update.newProvider()
		return true, nil
	}

	merged := existing.merge(update)
	if reflect.DeepEqual(existing, merged) {
		return false, nil
	}
	d.Providers[update.Name] = merged
	return true, nil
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
	d.Providers[provider.Name] = providerDTO{
		Enabled:          provider.Enabled,
		SnapInstanceName: provider.SnapInstanceName,
	}
	return nil
}

func (d *document) getProvider(name string) (Provider, bool) {
	dto, exists := d.Providers[name]
	return Provider{
		Name:             name,
		Enabled:          dto.Enabled,
		SnapInstanceName: dto.SnapInstanceName,
	}, exists
}

func (d *document) getProviders() map[string]Provider {
	providers := make(map[string]Provider, len(d.Providers))
	for name := range d.Providers {
		provider, _ := d.getProvider(name)
		providers[name] = provider
	}
	return providers
}
