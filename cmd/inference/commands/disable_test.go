package commands

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/snapd"
	"github.com/canonical/inference/internal/storage"
)

func TestDisableThenEnable(t *testing.T) {
	f := newEnableFixture(t)

	if err := execute(Disable(f.ctx), "gemma4"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	provider, err := f.storage.GetProvider("gemma4")
	if err != nil {
		t.Fatal(err)
	}
	if provider.Enabled {
		t.Fatal("gemma4 should be disabled in the storage")
	}
	if got, want := f.stdout(), "Disabled gemma4\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if f.discovered.Load() != 1 {
		t.Fatalf("model discovery triggered %d times, want 1", f.discovered.Load())
	}

	if err := execute(Enable(f.ctx), "gemma4"); err != nil {
		t.Fatalf("enable: %v", err)
	}
	provider, err = f.storage.GetProvider("gemma4")
	if err != nil {
		t.Fatal(err)
	}
	if !provider.Enabled {
		t.Fatal("gemma4 should be enabled in the storage")
	}
	if f.discovered.Load() != 2 {
		t.Fatalf("model discovery triggered %d times, want 2", f.discovered.Load())
	}
}

func TestDisableAlreadyDisabledSucceeds(t *testing.T) {
	f := newEnableFixture(t)
	if _, err := f.storage.DisableProvider("gemma4"); err != nil {
		t.Fatal(err)
	}

	if err := execute(Disable(f.ctx), "gemma4"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if got, want := f.stdout(), "gemma4 is already disabled\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if f.discovered.Load() != 0 {
		t.Fatalf("model discovery triggered %d times, want 0", f.discovered.Load())
	}
}

func TestDisableRejectsUnknownAndNotInstalledProviders(t *testing.T) {
	for name, wantErr := range map[string]string{
		"unknown": "unknown provider",
		"qwen3":   "not installed",
	} {
		f := newEnableFixture(t)
		err := execute(Disable(f.ctx), name)
		if err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Fatalf("disable %s: got error %v, want containing %q", name, err, wantErr)
		}
		if f.discovered.Load() != 0 {
			t.Fatalf("disable %s: model discovery should not be triggered on failure", name)
		}
	}
}

func TestDisableSkipsDiscoveryWhenServiceIsInactive(t *testing.T) {
	f := newEnableFixture(t)
	f.ctx.SnapdClient = newEnableSnapdClient(t, map[string]string{"gemma4": snapd.SnapStatusActive}, false)

	t.Setenv("SNAP_INSTANCE_NAME", common.InferenceSnapName)
	f.ctx.SnapdClient = newEnableSnapdClient(t, map[string]string{"gemma4": snapd.SnapStatusActive, common.InferenceSnapName: snapd.ServiceStatusInactive}, false)

	if err := execute(Disable(f.ctx), "gemma4"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if f.discovered.Load() != 0 {
		t.Fatalf("model discovery triggered %d times, want 0", f.discovered.Load())
	}
	provider, err := f.storage.GetProvider("gemma4")
	if err != nil {
		t.Fatal(err)
	}
	if provider.Enabled {
		t.Fatal("storage should still be updated")
	}
}

func TestDisableWarnsWhenDiscoveryFails(t *testing.T) {
	f := newEnableFixture(t)
	f.ctx.HTTPPort = "1"

	if err := execute(Disable(f.ctx), "gemma4"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if got, want := f.stdout(), "Disabled gemma4\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if !strings.Contains(f.stderr(), "warning: triggering model discovery failed") {
		t.Fatalf("stderr = %q, want model discovery warning", f.stderr())
	}
	provider, err := f.storage.GetProvider("gemma4")
	if err != nil {
		t.Fatal(err)
	}
	if provider.Enabled {
		t.Fatal("storage should still be updated")
	}
}

func TestDisableRequiresOneArgument(t *testing.T) {
	f := newEnableFixture(t)
	if err := execute(Disable(f.ctx)); err == nil {
		t.Fatal("expected error without arguments")
	}
	if err := execute(Disable(f.ctx), "a", "b"); err == nil {
		t.Fatal("expected error with two arguments")
	}
}

func TestDisableRequiresSudoWhenStorageIsNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	f := newEnableFixture(t)
	dir := filepath.Dir(f.storagePath)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	err := execute(Disable(f.ctx), "gemma4")
	if err == nil || !strings.Contains(err.Error(), "Try again using sudo") {
		t.Fatalf("got error %v, want sudo hint", err)
	}
	if f.discovered.Load() != 0 {
		t.Fatal("model discovery should not be triggered when saving fails")
	}
}

func TestDisableByProviderNameDifferentFromSnapName(t *testing.T) {
	f := newEnableFixture(t)
	instance := "gemma4"
	if err := f.storage.UpsertProviders([]storage.PartialProvider{{Name: "gemma4.work", SnapInstanceName: &instance}}); err != nil {
		t.Fatal(err)
	}

	if err := execute(Disable(f.ctx), "gemma4.work"); err != nil {
		t.Fatalf("disable: %v", err)
	}

	providers, err := f.storage.GetProviders()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]storage.Provider{"gemma4.work": {Name: "gemma4.work", Enabled: false, SnapInstanceName: &instance}}
	if !reflect.DeepEqual(providers, want) {
		t.Fatalf("got %+v, want %+v", providers, want)
	}
	if got, want := f.stdout(), "Disabled gemma4.work\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}
