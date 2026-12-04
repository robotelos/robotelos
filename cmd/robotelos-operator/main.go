// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-operator reconciles Robotelos runtime pools in Kubernetes.
package main

import (
	"os"

	"github.com/robotelos/robotelos/internal/version"
	operatorapp "github.com/robotelos/robotelos/operator/app/operator"
)

func main() {
	if version.HandleFlag("robotelos-operator", os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(operatorapp.Execute())
}
