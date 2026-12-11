// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-data-plane runs the Robotelos Data Plane. It takes no arguments except --version and --help;
// the environment configures it.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	dataplaneapp "github.com/robotelos/robotelos/runtime/dataplane/app"
)

const envDoc = `The variables are documented in the package doc of runtime/dataplane/app (ROBOTELOS_DATAPLANE_ROLES, ROBOTELOS_ENGINE_*)
and, for the gateway role, in deploy/gateway/README.md (ROBOTELOS_GATEWAY_*).`

func main() {
	os.Exit(version.ServerMain("robotelos-data-plane", envDoc, os.Args[1:], os.Stdout, os.Stderr, dataplaneapp.Execute))
}
