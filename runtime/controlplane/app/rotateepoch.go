// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlplaneapp

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// rotateEpochTimeout bounds the whole command.
const rotateEpochTimeout = 2 * time.Minute

// RotateEpoch is "robotelos-control-plane rotate-epoch --yes"; args are the arguments after "rotate-epoch".
// Revisions and generations are compared only within an epoch, and a fleet refuses a lower revision for ever. After
// the control database was restored to an earlier point its numbers are lower than what the fleets accepted;
// rotating the epoch is what makes them take it.
//
// It reads ROBOTELOS_CONTROL_DATABASE_URL, the control database as the robotelos_control role. That is not
// ROBOTELOS_DATABASE_URL, which this binary uses for the executions role. It returns 0 after a rotation and for
// --help, 1 when the rotation failed and 2 for a usage or configuration problem; nothing is connected before the
// arguments and the variable are checked. It never prints the URL.
func RotateEpoch(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	return clikit.Run(ctx, newRotateEpochCommand(getenv), append([]string{"rotate-epoch"}, args...), stdout, stderr)
}

// newRotateEpochCommand builds the command tree: a root named after the binary, so that errors and the usage hint
// name the whole command, and the rotate-epoch subcommand. RotateEpoch always selects the subcommand; the server is
// not a Cobra command (cmd/robotelos-control-plane starts it without arguments).
func newRotateEpochCommand(getenv func(string) string) *cobra.Command {
	root := clikit.New("robotelos-control-plane", "Run the Robotelos Control Plane")
	root.Args = clikit.NoArgs
	root.RunE = func(*cobra.Command, []string) error {
		return clikit.Usagef("the only subcommand is rotate-epoch, the server is configured by environment variables")
	}
	cmd := &cobra.Command{
		Use:   "rotate-epoch --yes",
		Short: "Rotate the control epoch after the control database was restored",
		Long: `Rotate the control epoch after the control database was restored to an earlier point.

Revisions and generations are compared only within an epoch, and a fleet refuses a lower revision for ever. Rotating
the epoch makes every fleet take the snapshot it is given next, whatever its revision. The command reads
ROBOTELOS_CONTROL_DATABASE_URL, the control database as the robotelos_control role.`,
		Example: "  ROBOTELOS_CONTROL_DATABASE_URL=... robotelos-control-plane rotate-epoch --yes",
		Args:    clikit.NoArgs,
	}
	confirmed := cmd.Flags().Bool("yes", false, "confirm the rotation")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if !*confirmed {
			return clikit.Usagef("rotating the epoch makes every fleet take the snapshot it is given next, whatever its revision: do it after restoring the control database, and re-run with --yes to confirm")
		}
		url := getenv("ROBOTELOS_CONTROL_DATABASE_URL")
		if url == "" {
			return clikit.Usagef("ROBOTELOS_CONTROL_DATABASE_URL is required: the control database as the robotelos_control role")
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), rotateEpochTimeout)
		defer cancel()
		conn, err := obs.Connect(ctx, url, obs.Providers{})
		if err != nil {
			return fmt.Errorf("connect to the control database: %w", err)
		}
		defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
		epoch, err := fleetsync.RotateEpoch(ctx, conn)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "rotated the control epoch:", epoch)
		return nil
	}
	root.AddCommand(cmd)
	return root
}
