// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-control-plane runs the Robotelos Control Plane.
package main

import (
	"os"

	controlplaneapp "github.com/robotelos/robotelos/runtime/app/controlplane"
)

func main() { os.Exit(controlplaneapp.Execute()) }
