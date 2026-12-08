// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command controlplane is the original entry point for the Robotelos Control Plane.
package main

import (
	"os"

	controlplaneapp "github.com/robotelos/robotelos/runtime/controlplane/app"
)

func main() { os.Exit(controlplaneapp.Execute()) }
