package commands

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/providers"
	"github.com/spf13/cobra"
)

type disableCommand struct {
	*common.Context
}

func Disable(ctx *common.Context) *cobra.Command {
	cmd := disableCommand{Context: ctx}
	return &cobra.Command{
		Use:               "disable <provider>",
		Short:             "Disable a provider",
		Long:              "Disable a provider when you want to temporarily exclude it from the Inference Manager.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: common.CompleteSnapNames,
		SilenceUsage:      true,
		RunE:              cmd.run,
	}
}

func (cmd *disableCommand) run(cobraCmd *cobra.Command, args []string) error {
	name := args[0]
	ctx := cobraCmd.Context()

	providerService := providers.NewService(cmd.SnapCatalog, cmd.SnapdClient, cmd.ShareProvidersPath, cmd.Storage)
	provider, err := providerService.Find(ctx, name)
	if err != nil {
		return common.FriendlySnapdError(err)
	}
	if !provider.Installed() {
		return fmt.Errorf("provider %q is not installed", name)
	}

	changed, err := cmd.Storage.SetProviderEnabled(name, false)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return common.ErrStorageAccessDenied
		}
		return fmt.Errorf("updating storage: %w", err)
	}

	if !changed {
		_, _ = fmt.Fprintf(cmd.Stdout, "%s is already disabled\n", name)
		return nil
	}

	_, _ = fmt.Fprintf(cmd.Stdout, "Disabled %s\n", name)
	if err := common.TriggerModelDiscovery(ctx, cmd.Context); err != nil && !errors.Is(err, common.ErrServiceInactive) {
		_, _ = fmt.Fprintf(cmd.Stderr, "warning: triggering model discovery failed: %v\n", err)
	}
	return nil
}
