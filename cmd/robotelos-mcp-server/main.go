// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-mcp-server serves the Robotelos management API over MCP.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/app/mcpserver"
)

func main() {
	if version.HandleFlag("robotelos-mcp-server", os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(mcpserver.Execute())
}
