// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command fleet-agent is the original entry point for the Robotelos fleet agent.
package main

import (
	"os"

	"github.com/robotelos/robotelos/operator/app/fleetagent"
)

func main() { os.Exit(fleetagent.Execute()) }
