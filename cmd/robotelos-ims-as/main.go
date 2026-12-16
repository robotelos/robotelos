// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-ims-as is the IMS Application Server: it takes call setups from the IMS core, checks them and hands
// them back. It takes no arguments except --version and --help; the environment configures it.
package main

import (
	"os"

	"github.com/robotelos/robotelos/ims/app"
	"github.com/robotelos/robotelos/internal/version"
)

const envDoc = `The variables start with ROBOTELOS_IMS_AS_ and are documented in the package doc of ims/app.`

func main() {
	os.Exit(version.ServerMain("robotelos-ims-as", envDoc, os.Args[1:], os.Stdout, os.Stderr, app.Execute))
}
