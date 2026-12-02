// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos is the original entry point for the Robotelos CLI.
package main

import (
	"os"

	"github.com/robotelos/robotelos/runtime/app/cli"
)

func main() { os.Exit(cli.Execute()) }
