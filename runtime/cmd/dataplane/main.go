// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command dataplane is the original entry point for the Robotelos Data Plane.
package main

import (
	"os"

	dataplaneapp "github.com/robotelos/robotelos/runtime/app/dataplane"
)

func main() { os.Exit(dataplaneapp.Execute()) }
