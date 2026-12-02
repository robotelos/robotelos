// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/obs"

	"github.com/spf13/cobra"
)

// rotateEpochCommand is "robotelos db rotate-epoch --yes". Revisions and generations are compared only within an
// epoch, and a fleet refuses a lower revision for ever. After the control database was restored to an earlier
// point its numbers are lower than what the fleets accepted; rotating the epoch is what makes them take it.
// It reads ROBOTELOS_DATABASE_URL, the control database, as a role that may update the epoch (the owner).
func rotateEpochCommand(cmd *cobra.Command, getenv func(string) string) commandAction {
	flags := cmd.Flags()
	confirmed := flags.Bool("yes", false, "confirm: every fleet will take the snapshot it is given next, whatever its revision")
	return func(ctx context.Context, _ []string, stdout, _ io.Writer) error {
		if !*confirmed {
			return errors.New("rotating the epoch makes every fleet take the snapshot it is given next, whatever its revision: do it after restoring the control database, and re-run with --yes to confirm")
		}
		url := getenv("ROBOTELOS_DATABASE_URL")
		if url == "" {
			return errors.New("ROBOTELOS_DATABASE_URL is required")
		}
		ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
		defer cancel()
		conn, err := obs.Connect(ctx, url, obs.Providers{})
		if err != nil {
			return fmt.Errorf("connect to the control database: %w", err)
		}
		defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
		epoch, err := fleetsync.RotateEpoch(ctx, conn)
		if err != nil {
			return err //nolint:wrapcheck // already says what failed
		}
		_, err = fmt.Fprintln(stdout, "rotated the control epoch:", epoch)
		return err
	}
}
