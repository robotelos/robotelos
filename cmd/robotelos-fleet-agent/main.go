// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-fleet-agent runs the Robotelos Fleet Agent.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/operator/app/fleetagent"
)

func main() {
	if version.HandleFlag("robotelos-fleet-agent", os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(fleetagent.Execute())
}
