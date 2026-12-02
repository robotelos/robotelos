// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-mcp-server serves the Robotelos management API over MCP.
package main

import (
	"os"

	"github.com/robotelos/robotelos/runtime/app/mcpserver"
)

func main() { os.Exit(mcpserver.Execute()) }
