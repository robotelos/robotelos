// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-fleet-agent runs the Robotelos Fleet Agent. It takes no arguments except --version and --help;
// the environment configures it.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/operator/app/fleetagent"
)

const envDoc = `The variables start with ROBOTELOS_FLEET_ and are read in operator/app/fleetagent/config.go;
ROBOTELOS_FLEET_CONFIG_FILE optionally names a YAML file with the same names (a nonempty variable wins).`

func main() {
	os.Exit(version.ServerMain("robotelos-fleet-agent", envDoc, os.Args[1:], os.Stdout, os.Stderr, fleetagent.Execute))
}
