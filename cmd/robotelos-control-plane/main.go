// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-control-plane runs the Robotelos Control Plane.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	controlplaneapp "github.com/robotelos/robotelos/runtime/app/controlplane"
)

func main() {
	if version.HandleFlag("robotelos-control-plane", os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(controlplaneapp.Execute())
}
