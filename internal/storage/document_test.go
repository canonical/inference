package storage

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestDocumentJSONContract(t *testing.T) {
	const data = `{"providers":{"gemma4":{"enabled":true},"qwen3-8":{"enabled":false}}}`
	var doc document
	if err := json.Unmarshal([]byte(data), &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]providerDTO{"gemma4": {Enabled: true}, "qwen3-8": {Enabled: false}}
	if !reflect.DeepEqual(doc.Providers, want) {
		t.Fatalf("got %+v, want %+v", doc.Providers, want)
	}
	got, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != data {
		t.Fatalf("got JSON %s, want %s", got, data)
	}
}

func TestValidateProviderName(t *testing.T) {
	for _, tt := range []struct {
		name    string
		wantErr bool
	}{
		{name: "provider.example-v1"},
		{name: "", wantErr: true},
		{name: ".", wantErr: true},
		{name: "..", wantErr: true},
		{name: "provider..name", wantErr: true},
		{name: "../victim", wantErr: true},
		{name: "nested/provider", wantErr: true},
		{name: `nested\provider`, wantErr: true},
		{name: "provider\x00name", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateProviderName(tt.name); (err != nil) != tt.wantErr {
				t.Fatalf("validateProviderName(%q) error = %v, wantErr %t", tt.name, err, tt.wantErr)
			}
		})
	}
}

func TestAddProvider(t *testing.T) {
	doc := document{}
	if err := doc.addProvider(Provider{Name: "gemma4", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if want := (map[string]providerDTO{"gemma4": {Enabled: true}}); !reflect.DeepEqual(doc.Providers, want) {
		t.Fatalf("got %+v, want %+v", doc.Providers, want)
	}
	if err := doc.addProvider(Provider{Name: "gemma4", Enabled: false}); !errors.Is(err, ErrProviderAlreadyExists) {
		t.Fatalf("got %v, want ErrProviderAlreadyExists", err)
	}
	if !doc.Providers["gemma4"].Enabled {
		t.Fatal("existing provider must not be overwritten")
	}
	if err := doc.addProvider(Provider{Name: "../bad"}); err == nil {
		t.Fatal("expected error for invalid provider name")
	}
}
