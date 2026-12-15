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

func TestDocumentJSONOmitsNilSnapInstanceName(t *testing.T) {
	const data = `{"providers":{"gemma4":{"enabled":true},"qwen3.8":{"enabled":true,"snap_instance_name":"qwen3-8"}}}`
	var doc document
	if err := json.Unmarshal([]byte(data), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Providers["gemma4"].SnapInstanceName != nil {
		t.Fatal("gemma4 must have no snap instance name")
	}
	if got := doc.Providers["qwen3.8"].SnapInstanceName; got == nil || *got != "qwen3-8" {
		t.Fatalf("got %v, want qwen3-8", got)
	}
	got, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != data {
		t.Fatalf("got JSON %s, want %s", got, data)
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
}

func TestValidateName(t *testing.T) {
	for _, tt := range []struct {
		name    string
		wantErr bool
	}{
		{name: "gemma4"},
		{name: "qwen3.8-gpu"},
		{name: "", wantErr: true},
		{name: ".", wantErr: true},
		{name: "..", wantErr: true},
		{name: "Qwen", wantErr: true},
		{name: "qwen_8", wantErr: true},
		{name: "qwen 8", wantErr: true},
		{name: "qwen/8", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateName(tt.name); (err != nil) != tt.wantErr {
				t.Fatalf("ValidateName(%q) error = %v, wantErr %t", tt.name, err, tt.wantErr)
			}
		})
	}
}

func TestSnapName(t *testing.T) {
	for instanceName, want := range map[string]string{
		"qwen3-8":     "qwen3-8",
		"qwen3-8_gpu": "qwen3-8",
		"qwen3-8_":    "qwen3-8",
		"":            "",
	} {
		if got := SnapName(instanceName); got != want {
			t.Errorf("SnapName(%q) = %q, want %q", instanceName, got, want)
		}
	}
}

func TestUpsertProvider(t *testing.T) {
	ptr := func(v string) *string { return &v }
	enabled, disabled := true, false
	doc := document{}

	for _, step := range []struct {
		name        string
		update      PartialProvider
		wantChanged bool
		want        providerDTO
	}{
		{
			name:        "insert defaults to enabled",
			update:      PartialProvider{Name: "gemma4"},
			wantChanged: true,
			want:        providerDTO{Enabled: true},
		},
		{
			name:   "nil fields leave existing entry alone",
			update: PartialProvider{Name: "gemma4"},
			want:   providerDTO{Enabled: true},
		},
		{
			name:        "instance name is merged",
			update:      PartialProvider{Name: "gemma4", SnapInstanceName: ptr("gemma4")},
			wantChanged: true,
			want:        providerDTO{Enabled: true, SnapInstanceName: ptr("gemma4")},
		},
		{
			name:   "same instance name is not a change",
			update: PartialProvider{Name: "gemma4", SnapInstanceName: ptr("gemma4")},
			want:   providerDTO{Enabled: true, SnapInstanceName: ptr("gemma4")},
		},
		{
			name:        "explicit enabled=false is applied",
			update:      PartialProvider{Name: "gemma4", Enabled: &disabled},
			wantChanged: true,
			want:        providerDTO{Enabled: false, SnapInstanceName: ptr("gemma4")},
		},
		{
			name:   "nil enabled keeps disabled state",
			update: PartialProvider{Name: "gemma4", SnapInstanceName: ptr("gemma4")},
			want:   providerDTO{Enabled: false, SnapInstanceName: ptr("gemma4")},
		},
		{
			name:        "explicit enabled=true is applied",
			update:      PartialProvider{Name: "gemma4", Enabled: &enabled},
			wantChanged: true,
			want:        providerDTO{Enabled: true, SnapInstanceName: ptr("gemma4")},
		},
	} {
		t.Run(step.name, func(t *testing.T) {
			changed, err := doc.upsertProvider(step.update)
			if err != nil {
				t.Fatal(err)
			}
			if changed != step.wantChanged {
				t.Fatalf("changed = %t, want %t", changed, step.wantChanged)
			}
			if got := doc.Providers["gemma4"]; !reflect.DeepEqual(got, step.want) {
				t.Fatalf("got %+v, want %+v", got, step.want)
			}
		})
	}

	if _, err := doc.upsertProvider(PartialProvider{Name: "../bad"}); err == nil {
		t.Fatal("expected error for invalid provider name")
	}
}
