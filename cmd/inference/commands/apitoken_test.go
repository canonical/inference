package commands

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/apitoken"
)

func runAPIToken(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := APIToken(&common.Context{Stdout: &out, Stderr: &out})
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	err := cmd.Execute()
	return out.String(), err
}

func TestAPITokenCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api-token")
	t.Setenv(apitoken.PathEnvVar, path)

	if _, err := runAPIToken(t); err == nil || !strings.Contains(err.Error(), "no API token found") {
		t.Fatalf("got %v, want missing token error", err)
	}

	first, err := runAPIToken(t, "--rotate")
	if err != nil {
		t.Fatal(err)
	}
	shown, err := runAPIToken(t)
	if err != nil || shown != first {
		t.Fatalf("got %q, %v; want %q", shown, err, first)
	}
	rotated, err := runAPIToken(t, "--rotate")
	if err != nil || rotated == first {
		t.Fatalf("rotate returned %q, %v", rotated, err)
	}
}
