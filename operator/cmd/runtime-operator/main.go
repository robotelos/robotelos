// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command runtime-operator is the original entry point for the Robotelos operator.
package main

import (
	"os"

	operatorapp "github.com/robotelos/robotelos/operator/app/operator"
)

func main() { os.Exit(operatorapp.Execute()) }
