package snap

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func newMockSnapctl(t *testing.T) (string, string) {
	t.Helper()

	binDir := t.TempDir()
	snapctlLog := filepath.Join(t.TempDir(), "snapctl.log")
	snapctlPath := filepath.Join(binDir, "snapctl")
	snapctl := `#!/bin/sh
printf '%s\n' "$*" >> "$SNAPCTL_LOG"
case "$1" in
    get)
        if [ "$2" = "-d" ]; then
            if [ "${TEST_CORS_SET:-}" = "1" ]; then
                printf '{"cors-allowed-origins": "%s", "host": "h", "port": 1}\n' "$TEST_CORS_ORIGINS"
            else
                printf '{"host": "h", "port": 1}\n'
            fi
            exit 0
        fi
        case "$2" in
            http.host) printf '%s\n' "$TEST_HOST" ;;
            http.port) printf '%s\n' "$TEST_PORT" ;;
            http.cors-allowed-origins) printf '%s\n' "$TEST_CORS_ORIGINS" ;;
            http.auth) printf '%s\n' "$TEST_AUTH" ;;
            *) exit 1 ;;
        esac
        ;;
    set|restart) ;;
    *) exit 1 ;;
esac
`
	if err := os.WriteFile(snapctlPath, []byte(snapctl), 0o755); err != nil {
		t.Fatal(err)
	}

	return binDir, snapctlLog
}

func TestConfigureHook(t *testing.T) {
	tests := []struct {
		name        string
		host        string
		port        string
		auth        string
		wantErr     string
		wantSnapctl string
	}{
		{name: "valid", host: "::1", port: "8400", wantSnapctl: "get http.host\nget http.port\nget http.auth\nrestart inference_gpu\n"},
		{name: "auth disabled", host: "::1", port: "8400", auth: "false", wantSnapctl: "get http.host\nget http.port\nget http.auth\nrestart inference_gpu\n"},
		{name: "invalid auth option", host: "::1", port: "8400", auth: "yes", wantErr: "http.auth must be true or false", wantSnapctl: "get http.host\nget http.port\nget http.auth\n"},
		{name: "empty host", port: "8400", wantErr: "http.host must not be empty", wantSnapctl: "get http.host\nget http.port\n"},
		{name: "non-numeric port", host: "127.0.0.1", port: "invalid", wantErr: "http.port must be an integer between 1 and 65535", wantSnapctl: "get http.host\nget http.port\n"},
		{name: "zero-prefixed port", host: "127.0.0.1", port: "08400", wantErr: "http.port must be an integer between 1 and 65535", wantSnapctl: "get http.host\nget http.port\n"},
		{name: "zero port", host: "127.0.0.1", port: "0", wantErr: "http.port must be an integer between 1 and 65535", wantSnapctl: "get http.host\nget http.port\n"},
		{name: "port too high", host: "127.0.0.1", port: "65536", wantErr: "http.port must be an integer between 1 and 65535", wantSnapctl: "get http.host\nget http.port\n"},
		{name: "oversized port", host: "127.0.0.1", port: "99999999999999999999", wantErr: "http.port must be an integer between 1 and 65535", wantSnapctl: "get http.host\nget http.port\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			binDir, snapctlLog := newMockSnapctl(t)

			command := exec.Command("sh", "hooks/configure")
			command.Env = append(os.Environ(),
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"SNAP_INSTANCE_NAME=inference_gpu",
				"TEST_HOST="+test.host,
				"TEST_PORT="+test.port,
				"TEST_AUTH="+test.auth,
				"SNAPCTL_LOG="+snapctlLog,
			)
			output, err := command.CombinedOutput()
			snapctlCommands, readErr := os.ReadFile(snapctlLog)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(snapctlCommands) != test.wantSnapctl {
				t.Fatalf("snapctl commands %q, want %q", snapctlCommands, test.wantSnapctl)
			}
			if test.wantErr != "" {
				if err == nil {
					t.Fatal("expected configure hook to fail")
				}
				if !strings.Contains(string(output), test.wantErr) {
					t.Fatalf("got output %q, want %q", output, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("configure hook failed: %v: %s", err, output)
			}
		})
	}
}

func TestPostRefreshHookInitializesMissingConfiguration(t *testing.T) {
	tests := []struct {
		name        string
		host        string
		port        string
		origins     string
		corsSet     bool
		wantSnapctl string
	}{
		{
			name:        "missing configuration",
			wantSnapctl: "get http.port\nset http.port=8400\nget http.host\nset http.host=127.0.0.1\nget -d http\nset http.cors-allowed-origins=localhost,*.localhost,127.0.0.1,[::1]\nget http.auth\nset http.auth=false\n",
		},
		{
			name:        "existing configuration",
			host:        "0.0.0.0",
			port:        "9000",
			origins:     "https://a.example",
			corsSet:     true,
			wantSnapctl: "get http.port\nget http.host\nget -d http\nget http.auth\nset http.auth=false\n",
		},
		{
			name:        "missing host",
			port:        "9000",
			wantSnapctl: "get http.port\nget http.host\nset http.host=127.0.0.1\nget -d http\nset http.cors-allowed-origins=localhost,*.localhost,127.0.0.1,[::1]\nget http.auth\nset http.auth=false\n",
		},
		{
			name:        "missing port",
			host:        "::1",
			wantSnapctl: "get http.port\nset http.port=8400\nget http.host\nget -d http\nset http.cors-allowed-origins=localhost,*.localhost,127.0.0.1,[::1]\nget http.auth\nset http.auth=false\n",
		},
		{
			name:        "explicitly empty CORS option",
			host:        "0.0.0.0",
			port:        "9000",
			corsSet:     true,
			wantSnapctl: "get http.port\nget http.host\nget -d http\nget http.auth\nset http.auth=false\n",
		},
		{
			name:        "missing CORS option",
			host:        "0.0.0.0",
			port:        "9000",
			wantSnapctl: "get http.port\nget http.host\nget -d http\nset http.cors-allowed-origins=localhost,*.localhost,127.0.0.1,[::1]\nget http.auth\nset http.auth=false\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			binDir, snapctlLog := newMockSnapctl(t)
			snapDir := t.TempDir()
			commonDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(snapDir, "onboarded-snaps.json"), []byte("{}"), 0o644); err != nil {
				t.Fatal(err)
			}

			corsSet := "0"
			if test.corsSet {
				corsSet = "1"
			}
			command := exec.Command("sh", "hooks/post-refresh")
			command.Env = append(os.Environ(),
				"TEST_CORS_SET="+corsSet,
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"SNAP="+snapDir,
				"SNAP_COMMON="+commonDir,
				"TEST_HOST="+test.host,
				"TEST_PORT="+test.port,
				"TEST_CORS_ORIGINS="+test.origins,
				"SNAPCTL_LOG="+snapctlLog,
			)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("post-refresh hook failed: %v: %s", err, output)
			}

			snapctlCommands, err := os.ReadFile(snapctlLog)
			if err != nil {
				t.Fatal(err)
			}
			if string(snapctlCommands) != test.wantSnapctl {
				t.Fatalf("snapctl commands %q, want %q", snapctlCommands, test.wantSnapctl)
			}
			if _, err := os.Stat(filepath.Join(commonDir, "onboarded-snaps.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInstallHookInitializesConfiguration(t *testing.T) {
	binDir, snapctlLog := newMockSnapctl(t)
	snapDir := t.TempDir()
	commonDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(snapDir, "onboarded-snaps.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("sh", "hooks/install")
	command.Env = append(os.Environ(),
		"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"SNAP="+snapDir,
		"SNAP_COMMON="+commonDir,
		"SNAPCTL_LOG="+snapctlLog,
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("install hook failed: %v: %s", err, output)
	}
	commands, err := os.ReadFile(snapctlLog)
	if err != nil {
		t.Fatal(err)
	}
	if want := "set http.port=8400\nset http.host=127.0.0.1\nset http.cors-allowed-origins=localhost,*.localhost,127.0.0.1,[::1]\nset http.auth=false\n"; string(commands) != want {
		t.Fatalf("snapctl commands %q, want %q", commands, want)
	}
	if _, err := os.Stat(filepath.Join(commonDir, "onboarded-snaps.json")); err != nil {
		t.Fatal(err)
	}
}

func TestSeedEnvironment(t *testing.T) {
	for _, corsOrigins := range []string{"", "https://a.example,*.b.example"} {
		t.Run(corsOrigins, func(t *testing.T) {
			binDir, snapctlLog := newMockSnapctl(t)
			commonDir := t.TempDir()
			dataDir := t.TempDir()
			command := exec.Command("bash", "local/seed-env.sh", "sh", "-c",
				`printf '%s\n' "$HTTP_HOST" "$HTTP_PORT" "$HTTP_CORS_ALLOWED_ORIGINS" "$HTTP_AUTH" "$API_KEY_PATH" "$INFERENCE_STORAGE_FILE"`)
			command.Env = append(os.Environ(),
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"TEST_HOST=::1",
				"TEST_PORT=9000",
				"TEST_CORS_ORIGINS="+corsOrigins,
				"TEST_AUTH=true",
				"SNAP_COMMON="+commonDir,
				"SNAP_DATA="+dataDir,
				"SNAPCTL_LOG="+snapctlLog,
			)
			output, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("seed environment failed: %v: %s", err, output)
			}
			if want := "::1\n9000\n" + corsOrigins + "\ntrue\n" + filepath.Join(commonDir, "api-key.txt") + "\n" + filepath.Join(dataDir, "storage.json") + "\n"; string(output) != want {
				t.Fatalf("environment output %q, want %q", output, want)
			}
		})
	}
}
