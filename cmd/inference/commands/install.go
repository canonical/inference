package commands

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/storage"
	"github.com/spf13/cobra"
)

type installCommand struct {
	ctx  *common.Context
	name string
}

func Install(ctx *common.Context) *cobra.Command {
	cmd := installCommand{
		ctx: ctx,
	}
	cobraCmd := &cobra.Command{
		Use:               "install <provider>",
		Short:             "Install a provider",
		Long:              "Install the inference snap with the provided name.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: common.CompleteSnapNames,
		SilenceUsage:      true,
		RunE:              cmd.run,
	}
	cobraCmd.Flags().StringVar(&cmd.name, "name", "", "custom provider name, defaults to <provider>")
	return cobraCmd
}

func (cmd *installCommand) run(cobraCmd *cobra.Command, args []string) error {
	snapName := args[0]
	name := cmd.name
	if name == "" {
		name = snapName
	}
	return cmd.install(cobraCmd, snapName, name)
}

func (cmd *installCommand) install(cobraCmd *cobra.Command, snapName, name string) error {
	// Validation of the snap is important to only allow snaps from the catalog to be installed
	if err := common.ValidateSnapName(cmd.ctx.SnapCatalog, snapName); err != nil {
		return err
	}
	if err := storage.ValidateName(name); err != nil {
		return err
	}
	if err := cmd.checkNameAvailable(snapName, name); err != nil {
		return err
	}

	providerExists, err := cmd.ctx.Storage.ProviderExists(name)
	if err != nil {
		return fmt.Errorf("checking if provider %s exists in storage: %w", name, err)
	}

	if !providerExists {
		if err := cmd.ctx.Storage.UpsertProviders([]storage.PartialProvider{{
			Name:             name,
			SnapInstanceName: &snapName,
		}}); err != nil {
			if errors.Is(err, fs.ErrPermission) {
				return common.ErrAccessDenied
			}
			return fmt.Errorf("adding %s to storage: %w", name, err)
		}
	}

	if err := common.InstallSnap(cobraCmd.Context(), cmd.ctx, snapName, name); err != nil {
		if !providerExists {
			removeErr := cmd.ctx.Storage.RemoveProvider(name)
			if removeErr != nil {
				_, _ = fmt.Fprintf(cmd.ctx.Stderr, "Failed to revert provider addition: %v\n", removeErr)
			}
		}
		return err
	}

	if providerExists {
		if err := cmd.ctx.Storage.UpsertProviders([]storage.PartialProvider{{
			Name:             name,
			SnapInstanceName: &snapName,
		}}); err != nil {
			return fmt.Errorf("updating %s in storage: %w", name, err)
		}
	}
	return nil
}

func (cmd *installCommand) checkNameAvailable(snapInstanceName, name string) error {
	providers, err := cmd.ctx.Storage.GetProviders()
	if err != nil {
		return fmt.Errorf("reading storage: %w", err)
	}
	if provider, exists := providers[name]; exists {
		if provider.SnapInstanceName != nil && *provider.SnapInstanceName != snapInstanceName {
			return fmt.Errorf("provider name %q is already in use", name)
		}
		if provider.SnapInstanceName == nil && name != snapInstanceName {
			return fmt.Errorf("provider name %q is already in use", name)
		}
	}

	for existingName, provider := range providers {
		if existingName == name {
			continue
		}
		legacyEntry := provider.SnapInstanceName == nil && existingName == snapInstanceName
		if legacyEntry || (provider.SnapInstanceName != nil && *provider.SnapInstanceName == snapInstanceName) {
			return fmt.Errorf("%s is already installed as provider %q", snapInstanceName, existingName)
		}
	}
	return nil
}
