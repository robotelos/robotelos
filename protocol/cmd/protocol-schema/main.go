// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command protocol-schema writes the JSON Schema of the RoboCoP version 1 wire
// types, generated from the Go types in package protocol.
//
//	protocol-schema [--out FILE]
//
// Exit status: 0 on success and for --help, 1 when the schema cannot be generated or written, 2 for wrong usage.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/protocol/schema"
)

// defaultOut is the schema file in the repository, relative to its root.
const defaultOut = "protocol/schema/robotelos-protocol-v1.schema.json"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main with its arguments and streams injected; it returns the exit status.
func run(args []string, stdout, stderr io.Writer) int {
	return clikit.Run(context.Background(), newCommand(), args, stdout, stderr)
}

// newCommand builds the protocol-schema command.
func newCommand() *cobra.Command {
	cmd := clikit.New("protocol-schema [--out FILE]", "Write the JSON Schema of the RoboCoP version 1 wire types")
	cmd.Example = "  protocol-schema --out protocol/schema/robotelos-protocol-v1.schema.json"
	out := cmd.Flags().String("out", defaultOut, "file to write")
	cmd.Args = clikit.NoArgs
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		b, err := schema.Generate()
		if err != nil {
			return fmt.Errorf("generate the schema: %w", err)
		}
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			return fmt.Errorf("write the schema: %w", err)
		}
		_, _ = fmt.Fprintln(c.OutOrStdout(), "wrote", *out)
		return nil
	}
	return cmd
}
