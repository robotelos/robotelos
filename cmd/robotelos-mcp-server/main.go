// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-mcp-server serves the Robotelos management API over MCP. It takes no arguments except --version
// and --help; the environment configures it.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/app/mcpserver"
)

const envDoc = `The variables start with ROBOTELOS_MCP_ and are documented in docs/architecture/mcp-clients.md.`

func main() {
	os.Exit(version.ServerMain("robotelos-mcp-server", envDoc, os.Args[1:], os.Stdout, os.Stderr, mcpserver.Execute))
}
