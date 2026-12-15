package main

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/canonical/inference/cmd/inference/common"
)

func TestShareProvidersPath(t *testing.T) {
	t.Run("override", func(t *testing.T) {
		t.Setenv(sharedProvidersPathEnvVar, "/override/providers")
		t.Setenv("SNAP", "/snap/inference/current")
		if got := shareProvidersPath(); got != "/override/providers" {
			t.Fatalf("got %q, want override path", got)
		}
	})

	t.Run("snap default", func(t *testing.T) {
		t.Setenv(sharedProvidersPathEnvVar, "")
		t.Setenv("SNAP", "/snap/inference/current")
		want := filepath.Join("/snap/inference/current", "share/providers")
		if got := shareProvidersPath(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		t.Setenv(sharedProvidersPathEnvVar, "")
		t.Setenv("SNAP", "")
		if got := shareProvidersPath(); got != "" {
			t.Fatalf("got %q, want empty path", got)
		}
	})
}

func TestHTTPHost(t *testing.T) {
	for _, test := range []struct {
		name string
		host string
		want string
	}{
		{name: "configured", host: "::1", want: "::1"},
		{name: "default", want: defaultHTTPHost},
		{name: "wildcard", host: "0.0.0.0", want: defaultHTTPHost},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(httpHostEnvVar, test.host)
			if got := httpHost(); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestHTTPPort(t *testing.T) {
	t.Setenv(httpPortEnvVar, "")
	if got := httpPort(); got != defaultHTTPPort {
		t.Fatalf("got %q, want %q", got, defaultHTTPPort)
	}

	t.Setenv(httpPortEnvVar, "8401")
	if got := httpPort(); got != "8401" {
		t.Fatalf("got %q, want %q", got, "8401")
	}
}

func TestAPIAuthOptionsFromEnvironment(t *testing.T) {
	for _, test := range []struct {
		name        string
		auth        string
		keyPath     string
		wantEnabled bool
		wantPath    string
		wantErr     string
	}{
		{name: "default"},
		{name: "disabled", auth: "false", keyPath: "/key", wantPath: "/key"},
		{name: "enabled", auth: "true", keyPath: "/key", wantEnabled: true, wantPath: "/key"},
		{name: "enabled without key path", auth: "true", wantErr: "API_KEY_PATH must be set when HTTP_AUTH is true"},
		{name: "invalid auth setting", auth: "yes", wantErr: "HTTP_AUTH must be true or false"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(httpAuthEnvVar, test.auth)
			t.Setenv(apiKeyPathEnvVar, test.keyPath)

			enabled, keyPath, err := apiAuthOptionsFromEnvironment()
			if test.wantErr != "" {
				if err == nil || err.Error() != test.wantErr {
					t.Fatalf("got error %v, want %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if enabled != test.wantEnabled || keyPath != test.wantPath {
				t.Fatalf("got (%t, %q), want (%t, %q)", enabled, keyPath, test.wantEnabled, test.wantPath)
			}
		})
	}
}

func TestRootIncludesCommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	ctx := &common.Context{Stdout: &stdout, Stderr: &stderr}
	rootCmd := root(ctx)

	for _, name := range []string{"find", "providers", "install", "remove", "status"} {
		cmd, _, err := rootCmd.Find([]string{name})
		if err != nil {
			t.Fatal(err)
		}
		if cmd == rootCmd || cmd.Name() != name {
			t.Fatalf("%s subcommand is not registered", name)
		}
	}
}

func TestCommandGroups(t *testing.T) {
	var stdout, stderr bytes.Buffer
	ctx := &common.Context{Stdout: &stdout, Stderr: &stderr}
	rootCmd := root(ctx)

	commandGroups := map[string]string{
		"status":    basicsGroupID,
		"models":    basicsGroupID,
		"hardware":  basicsGroupID,
		"find":      providersGroupID,
		"providers": providersGroupID,
		"info":      providersGroupID,
		"install":   providersGroupID,
		"remove":    providersGroupID,
	}

	for name, wantGroup := range commandGroups {
		t.Run(name, func(t *testing.T) {
			cmd, _, err := rootCmd.Find([]string{name})
			if err != nil {
				t.Fatal(err)
			}
			if cmd.GroupID != wantGroup {
				t.Errorf("got GroupID %q, want %q", cmd.GroupID, wantGroup)
			}
			if !rootCmd.ContainsGroup(wantGroup) {
				t.Errorf("group %q is not registered", wantGroup)
			}
		})
	}
}

func TestRootIncludesModelsCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	ctx := &common.Context{Stdout: &stdout, Stderr: &stderr}
	rootCmd := root(ctx)
	cmd, _, err := rootCmd.Find([]string{"models"})
	if err != nil {
		t.Fatal(err)
	}
	if cmd == rootCmd || cmd.Name() != "models" {
		t.Fatal("models subcommand is not registered")
	}
}

func TestRootRejectsUnknownCommand(t *testing.T) {
	for _, test := range []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{name: "unknown command", args: []string{"bogus"}, wantErr: true},
		{name: "unknown command with help flag", args: []string{"blah", "-h"}, wantErr: true},
		{name: "no args", args: nil, wantErr: false},
		{name: "help flag", args: []string{"-h"}, wantErr: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			ctx := &common.Context{Stdout: &stdout, Stderr: &stderr}
			rootCmd := root(ctx)
			rootCmd.SetArgs(test.args)

			err := rootCmd.Execute()
			if test.wantErr && err == nil {
				t.Fatalf("got nil error, want error for args %v", test.args)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("got error %v, want nil for args %v", err, test.args)
			}
		})
	}
}

func TestStorageFilePath(t *testing.T) {
	t.Setenv("SNAP_DATA", "/snap/data")
	for _, test := range []struct {
		name    string
		env     string
		want    string
		wantErr bool
	}{
		{name: "missing", wantErr: true},
		{name: "custom", env: "/custom/storage.json", want: "/custom/storage.json"},
		{name: "expanded custom", env: "$SNAP_DATA/custom.json", want: "/snap/data/custom.json"},
		{name: "empty after expansion", env: "$UNSET_STORAGE_PATH", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(storageFileEnvVar, test.env)
			t.Setenv("UNSET_STORAGE_PATH", "")
			got, err := storageFilePath()
			if test.wantErr {
				if err == nil || err.Error() != "INFERENCE_STORAGE_FILE must be set" {
					t.Fatalf("got error %v, want missing storage path error", err)
				}
				return
			}
			if err != nil || got != test.want {
				t.Fatalf("got %q, %v; want %q, nil", got, err, test.want)
			}
		})
	}
}
