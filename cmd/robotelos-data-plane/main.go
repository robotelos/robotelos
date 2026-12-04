// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-data-plane runs the Robotelos Data Plane.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	dataplaneapp "github.com/robotelos/robotelos/runtime/app/dataplane"
)

func main() {
	if version.HandleFlag("robotelos-data-plane", os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(dataplaneapp.Execute())
}
