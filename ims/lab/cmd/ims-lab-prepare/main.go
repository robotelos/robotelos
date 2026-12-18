//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command ims-lab-prepare prepares a fresh IMS lab for the spoken call (deploy/ims-lab/README.md).
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/robotelos/robotelos/ims/lab"
)

func main() {
	if err := lab.PrepareSpokenCall(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("The spoken call is prepared: both phones and the room are registered")
}
