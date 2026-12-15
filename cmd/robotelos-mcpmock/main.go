// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-mcpmock is the mock MCP server that stands in for a customer's MCP server in tests. It takes no
// arguments except --version and --help; the environment configures it, and the secret comes from a file.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/app/mcpmock"
)

const envDoc = `The variables start with ROBOTELOS_MCPMOCK_ and are documented in docs/architecture/mcp-mock-server.md.`

func main() {
	os.Exit(version.ServerMain("robotelos-mcpmock", envDoc, os.Args[1:], os.Stdout, os.Stderr, mcpmock.Execute))
}
