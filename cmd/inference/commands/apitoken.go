package commands

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/canonical/inference/cmd/inference/common"
	"github.com/canonical/inference/internal/apitoken"
	"github.com/spf13/cobra"
)

type apiTokenCommand struct {
	ctx    *common.Context
	rotate bool
}

func APIToken(ctx *common.Context) *cobra.Command {
	cmd := apiTokenCommand{ctx: ctx}
	cobraCmd := &cobra.Command{
		Use:               "api-token",
		Short:             "Show the API token for the inference proxy",
		Long:              "Show the API token that clients must send as a bearer token to use the inference proxy. Requires root.",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		SilenceUsage:      true,
		RunE:              cmd.run,
	}
	cobraCmd.Flags().BoolVar(&cmd.rotate, "rotate", false, "generate a new token, invalidating the current one")
	return cobraCmd
}

func (cmd *apiTokenCommand) run(cobraCmd *cobra.Command, _ []string) error {
	path := apitoken.DefaultPath()
	if path == "" {
		return errors.New("API token location is not configured")
	}

	var token string
	var err error
	if cmd.rotate {
		token, err = apitoken.Rotate(path)
	} else {
		token, err = apitoken.Read(path)
	}
	switch {
	case errors.Is(err, fs.ErrPermission):
		return errors.New("permission denied: run this command with sudo")
	case errors.Is(err, apitoken.ErrNotFound):
		return errors.New("no API token found: start the inference daemon or use --rotate")
	case err != nil:
		return err
	}
	_, err = fmt.Fprintln(cmd.ctx.Stdout, token)
	return err
}
