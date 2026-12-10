package commands

import (
	"errors"
	"fmt"
	"os"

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
		ValidArgsFunction: common.CompleteSnapNames,
		SilenceUsage:      true,
		RunE:              cmd.run,
	}
	return cobraCmd
}

func (cmd *removeCommand) run(cobraCmd *cobra.Command, args []string) error {
	return cmd.remove(cobraCmd, args[0])
}

func (cmd *removeCommand) remove(cobraCmd *cobra.Command, name string) error {
	// Validation of the provider is important to only allow snaps from the catalog to be removed
	if err := common.ValidateSnapName(cmd.ctx.SnapCatalog, name); err != nil {
		return err
	}

	provider, providerErr := cmd.ctx.Storage.GetProvider(name)
	if providerErr != nil && !errors.Is(providerErr, storage.ErrProviderNotFound) {
		return fmt.Errorf("getting provider %s from storage: %w", name, providerErr)
	}

	removed := false
	if providerErr == nil {
		err := cmd.ctx.Storage.RemoveProvider(name)
		if err != nil && !errors.Is(err, storage.ErrProviderNotFound) {
			return fmt.Errorf("removing %s from storage: %w", name, err)
		}
		removed = err == nil
	}

	if err := common.RemoveSnap(cobraCmd.Context(), cmd.ctx, name); err != nil {
		if removed {
			if addError := cmd.ctx.Storage.AddProvider(name, provider); addError != nil {
				fmt.Fprintf(os.Stderr, "restoring provider %s to storage: %v\n", name, addError)
			}
		}

		return err
	}

	return nil
}
