// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-operator reconciles Robotelos runtime pools in Kubernetes.
package main

import (
	"os"

	operatorapp "github.com/robotelos/robotelos/operator/app/operator"
)

func main() { os.Exit(operatorapp.Execute()) }
