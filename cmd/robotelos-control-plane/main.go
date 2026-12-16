// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-control-plane runs the Robotelos Control Plane. "robotelos-control-plane rotate-epoch --yes"
// rotates the control epoch after the control database was restored; see controlplaneapp.RotateEpoch.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/robotelos/robotelos/internal/version"
	controlplaneapp "github.com/robotelos/robotelos/runtime/controlplane/app"
)

// usage is printed for --help or -h as the only argument.
const usage = `Usage:
  robotelos-control-plane              run the server
  robotelos-control-plane rotate-epoch --yes   start a new control epoch after the control database was restored
  robotelos-control-plane --version    print the version

The server takes no arguments; it is configured by environment variables (ROBOTELOS_CONTROLPLANE_ROLES,
ROBOTELOS_DATABASE_URL, ROBOTELOS_WEB_*, ROBOTELOS_CONTROLPLANE_DIAG_ADDR, OTEL_* and others), documented in the
package doc of runtime/controlplane/app (main.go).

Run 'robotelos-control-plane rotate-epoch --help' for the subcommand.
`

func main() {
	if version.HandleFlag("robotelos-control-plane", os.Args[1:], os.Stdout) {
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "--help" || os.Args[1] == "-h") {
		_, _ = fmt.Fprint(os.Stdout, usage)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "rotate-epoch" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := controlplaneapp.RotateEpoch(ctx, os.Args[2:], os.Getenv, os.Stdout, os.Stderr)
		stop()
		os.Exit(code)
	}
	if len(os.Args) > 1 {
		// The server takes no arguments: a mistyped subcommand must not start it.
		fmt.Fprintf(os.Stderr, "robotelos-control-plane: unknown argument %q; the only subcommand is rotate-epoch, the server is configured by environment variables\n", os.Args[1])
		os.Exit(2)
	}
	os.Exit(controlplaneapp.Execute())
}
