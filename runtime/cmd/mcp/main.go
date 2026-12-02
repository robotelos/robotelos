// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command mcp is the original entry point for the Robotelos MCP server.
package main

import (
	"os"

	"github.com/robotelos/robotelos/runtime/app/mcpserver"
)

func main() { os.Exit(mcpserver.Execute()) }
