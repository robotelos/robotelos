// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/version"
)

// versionCommand prints the build of this CLI: one line, or the whole version.Info as JSON. It needs no
// context, login or network.
func versionCommand(cmd *cobra.Command) commandAction {
	cmd.Short = "Print the build of this CLI"
	cmd.Args = cobra.NoArgs
	format := outputFlag(cmd.Flags())
	return func(_ context.Context, _ []string, out, _ io.Writer) error {
		if err := validateOutput(*format); err != nil {
			return err
		}
		info := version.Get()
		if *format == "json" {
			return writeJSON(out, info)
		}
		_, err := fmt.Fprintln(out, info.String("robotelos"))
		return err
	}
}
