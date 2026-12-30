// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-participation runs the sweep for calls of an owner that stopped, and the search for leftovers on the media server,
// and exports their metrics. No assistant can come in through it, and nothing deploys it yet (no image, no chart). It takes no arguments
// except --version and --help; the environment configures it.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/participation/participationapp"
)

const envDoc = `The variables start with ROBOTELOS_PARTICIPATION_ and are documented in the package doc of runtime/participation/participationapp.
Telemetry follows the OTEL_* variables; set OTEL_METRICS_EXPORTER to export the metrics. Nothing deploys this process yet.`

func main() {
	os.Exit(version.ServerMain("robotelos-participation", envDoc, os.Args[1:], os.Stdout, os.Stderr, participationapp.Execute))
}
