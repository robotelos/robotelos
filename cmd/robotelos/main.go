// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos runs the Robotelos management CLI.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/app/cli"
)

func main() {
	if version.HandleFlag("robotelos", os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(cli.Execute())
}
