// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-fleet-agent runs the Robotelos Fleet Agent.
package main

import (
	"os"

	"github.com/robotelos/robotelos/operator/app/fleetagent"
)

func main() { os.Exit(fleetagent.Execute()) }
