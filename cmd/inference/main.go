package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/canonical/inference/cmd/inference/commands"
	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
	"github.com/canonical/inference/internal/storage"
	"github.com/spf13/cobra"
)

const (
	sharedProvidersPathEnvVar = "SHARED_PROVIDERS_PATH"
	storageFileEnvVar         = "INFERENCE_STORAGE_FILE"
	httpHostEnvVar            = "HTTP_HOST"
	httpPortEnvVar            = "HTTP_PORT"
	httpAuthEnvVar            = "HTTP_AUTH"
	apiKeyPathEnvVar          = "API_KEY_PATH"
	defaultHTTPHost           = "127.0.0.1"
	defaultHTTPPort           = "8400"

	basicsGroupID    = "basics"
	providersGroupID = "providers"
	debugGroupID     = "debug"
)

func init() {
	cobra.EnableCommandSorting = false
}

func main() {
	storagePath, err := storageFilePath()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "reading CLI configuration: %v\n", err)
		os.Exit(1)
	}

	httpAuth, apiKeyPath, err := apiAuthOptionsFromEnvironment()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "reading CLI configuration: %v\n", err)
		os.Exit(1)
	}

	ctx := &common.Context{
		Stdout:             os.Stdout,
		Stderr:             os.Stderr,
		SnapdClient:        snapd.NewClient(),
		SnapCatalog:        snapcatalog.NewReader(),
		ShareProvidersPath: shareProvidersPath(),
		Storage:            storage.NewWithPath(storagePath),
		HTTPHost:           httpHost(),
		HTTPPort:           httpPort(),
		HTTPAuth:           httpAuth,
		APIKeyPath:         apiKeyPath,
	}

	commandCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Stop intercepting once the first interrupt arrives so a second one
	// force-quits instead of being swallowed by the abort window.
	go func() {
		<-commandCtx.Done()
		stop()
	}()

	if err := root(ctx).ExecuteContext(commandCtx); err != nil {
		os.Exit(1)
	}
}

func shareProvidersPath() string {
	if path := os.Getenv(sharedProvidersPathEnvVar); path != "" {
		return path
	}
	if snapRoot := os.Getenv("SNAP"); snapRoot != "" {
		return filepath.Join(snapRoot, "share/providers")
	}
	return ""
}

func storageFilePath() (string, error) {
	path := os.ExpandEnv(os.Getenv(storageFileEnvVar))
	if path == "" {
		return "", fmt.Errorf("%s must be set", storageFileEnvVar)
	}
	return path, nil
}

func httpHost() string {
	host := os.Getenv(httpHostEnvVar)
	if host == "" || host == "0.0.0.0" {
		return defaultHTTPHost
	}
	return host
}

func httpPort() string {
	if port := os.Getenv(httpPortEnvVar); port != "" {
		return port
	}
	return defaultHTTPPort
}

func apiAuthOptionsFromEnvironment() (bool, string, error) {
	authRequired := false
	switch os.Getenv(httpAuthEnvVar) {
	case "", "false":
	case "true":
		authRequired = true
	default:
		return false, "", fmt.Errorf("%s must be true or false", httpAuthEnvVar)
	}

	apiKeyPath := os.Getenv(apiKeyPathEnvVar)
	if authRequired && apiKeyPath == "" {
		return false, "", fmt.Errorf("%s must be set when %s is true", apiKeyPathEnvVar, httpAuthEnvVar)
	}
	return authRequired, apiKeyPath, nil
}

func root(ctx *common.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:               "inference",
		Long:              "The inference CLI lets you discover and manage local inference on your machine.",
		SilenceUsage:      true,
		ValidArgsFunction: cobra.NoFileCompletions,
	}
	cmd.CompletionOptions.HiddenDefaultCmd = true
	cmd.SetOut(ctx.Stdout)
	cmd.SetErr(ctx.Stderr)
	addCommandGroup(cmd, basicsGroupID, "Basics:",
		commands.Status(ctx),
		commands.Models(ctx),
		commands.Hardware(ctx),
	)
	addCommandGroup(cmd, providersGroupID, "Provider Management:",
		commands.Find(ctx),
		commands.Providers(ctx),
		commands.Info(ctx),
		commands.Install(ctx),
		commands.Remove(ctx),
		commands.Enable(ctx),
		commands.Disable(ctx),
	)
	addCommandGroup(cmd, debugGroupID, "Troubleshooting:",
		commands.Debug(ctx),
	)
	return cmd
}

func addCommandGroup(root *cobra.Command, id, title string, cmds ...*cobra.Command) {
	root.AddGroup(&cobra.Group{ID: id, Title: title})
	for _, cmd := range cmds {
		cmd.GroupID = id
		root.AddCommand(cmd)
	}
}
