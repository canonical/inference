package storage

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

type Document struct {
	Providers map[string]Provider `json:"providers"`
}

type Provider struct {
	Enabled          bool    `json:"enabled"`
	SnapInstanceName *string `json:"snap_instance_name,omitempty"`
}

type PartialProvider struct {
	Name             string
	Enabled          *bool
	SnapInstanceName *string
}

func (p Provider) merge(update PartialProvider) Provider {
	if update.Enabled != nil {
		p.Enabled = *update.Enabled
	}
	if update.SnapInstanceName != nil {
		p.SnapInstanceName = update.SnapInstanceName
	}
	return p
}

func (p PartialProvider) newProvider() Provider {
	return Provider{Enabled: true}.merge(p)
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

func (d *Document) upsertProvider(update PartialProvider) (changed bool, err error) {
	if err := validateProviderName(update.Name); err != nil {
		return false, err
	}

	if d.Providers == nil {
		d.Providers = make(map[string]Provider)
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
