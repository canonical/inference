package commands

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/storage"
	"github.com/spf13/cobra"
)

type removeCommand struct {
	ctx *common.Context
}

func Remove(ctx *common.Context) *cobra.Command {
	cmd := removeCommand{
		ctx: ctx,
	}
	cobraCmd := &cobra.Command{
		Use:               "remove <provider>",
		Short:             "Remove a provider",
		Long:              "Remove the inference snap with the provided name.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: common.CompleteProviderNames(ctx),
		SilenceUsage:      true,
		RunE:              cmd.run,
	}
	return cobraCmd
}

func (cmd *removeCommand) run(cobraCmd *cobra.Command, args []string) error {
	return cmd.remove(cobraCmd, args[0])
}

func (cmd *removeCommand) remove(cobraCmd *cobra.Command, name string) error {
	provider, err := cmd.ctx.Storage.GetProvider(name)
	if err != nil {
		if errors.Is(err, storage.ErrProviderNotFound) {
			return fmt.Errorf("provider %s %w", name, storage.ErrProviderNotFound)
		}
		return fmt.Errorf("reading storage: %w", err)
	}

	providerName := provider.Name
	snapInstanceName := provider.Name
	if provider.SnapInstanceName != nil {
		snapInstanceName = *provider.SnapInstanceName
	}

	// Validation of the snap is important to only allow snaps from the catalog to be removed
	if err := common.ValidateSnapName(cmd.ctx.SnapCatalog, storage.SnapName(snapInstanceName)); err != nil {
		return err
	}
	err = cmd.ctx.Storage.RemoveProvider(providerName)
	if err != nil && !errors.Is(err, storage.ErrProviderNotFound) {
		if errors.Is(err, fs.ErrPermission) {
			return common.ErrAccessDenied
		}
		return fmt.Errorf("removing %s from storage: %w", providerName, err)
	}
	removed := err == nil

	if err := common.RemoveSnap(cobraCmd.Context(), cmd.ctx, snapInstanceName, providerName); err != nil {
		if removed {
			if addError := cmd.ctx.Storage.AddProvider(provider); addError != nil {
				_, _ = fmt.Fprintf(cmd.ctx.Stderr, "restoring provider %s to storage: %v\n", providerName, addError)
			}
		}
		return err
	}
	return nil
}
