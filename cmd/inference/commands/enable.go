package commands

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/providers"
	"github.com/spf13/cobra"
)

var errStorageAccessDenied = errors.New("permission denied. Try again using sudo")

type enableCommand struct {
	*common.Context
}

func Enable(ctx *common.Context) *cobra.Command {
	cmd := enableCommand{Context: ctx}
	return &cobra.Command{
		Use:               "enable <provider>",
		Short:             "Enable a provider",
		Long:              "Enable an installed provider so its models are visible and usage is allowed.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: common.CompleteSnapNames,
		SilenceUsage:      true,
		RunE:              cmd.run,
	}
}

func (cmd *enableCommand) run(cobraCmd *cobra.Command, args []string) error {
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

	changed, err := cmd.Storage.SetProviderEnabled(name, true)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return errStorageAccessDenied
		}
		return fmt.Errorf("updating storage: %w", err)
	}

	if changed {
		_, _ = fmt.Fprintf(cmd.Stdout, "Enabled %s\n", name)
	} else {
		_, _ = fmt.Fprintf(cmd.Stdout, "%s is already enabled\n", name)
	}

	if err := common.TriggerModelDiscovery(ctx, cmd.Context); err != nil && !errors.Is(err, common.ErrServiceInactive) {
		_, _ = fmt.Fprintf(cmd.Stderr, "warning: triggering model discovery failed: %v\n", err)
	}
	return nil
}
