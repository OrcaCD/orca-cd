package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/OrcaCD/orca-cd/internal/agent/selfupdate"
	"github.com/spf13/cobra"
)

func newSelfUpdateCmd(run func(ctx context.Context, params selfupdate.Params) int) *cobra.Command {
	var raw string
	cmd := &cobra.Command{
		Use:    "self-update",
		Short:  "Recreate the agent container with a new image (started by the agent)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var params selfupdate.Params
			if err := json.Unmarshal([]byte(raw), &params); err != nil {
				return fmt.Errorf("read --params: %w", err)
			}
			compose := params.Compose
			if params.RequestID == "" || params.ImageRef == "" || params.OldImageID == "" || params.NewImageID == "" ||
				compose.Name == "" || compose.Service == "" || compose.WorkingDir == "" || len(compose.ConfigFiles) == 0 {
				return errors.New("--params is incomplete")
			}

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			code := run(ctx, params)
			stop()
			if code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&raw, "params", "", "what to update, as JSON")
	_ = cmd.MarkFlagRequired("params")
	return cmd
}

func runSelfUpdate(ctx context.Context, params selfupdate.Params) int {
	return selfupdate.Execute(ctx, params, os.Stdout)
}
