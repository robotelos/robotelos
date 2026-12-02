// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !devtools

package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"
)

// testControlsCommand is not part of a release build: the control agents are a development tool.
func testControlsCommand(cmd *cobra.Command) commandAction {
	cmd.Flags().String("profile", "live", "live or scripted")
	cmd.Flags().StringArray("control", nil, "a control to run; repeat for several (default all)")
	return func(_ context.Context, _ []string, _, _ io.Writer) error {
		return &exitError{Code: 2, Msg: "robotelos test controls needs a build with -tags devtools: go build -tags devtools ./runtime/cmd/robotelos"}
	}
}
