// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

func TestDeliveryCheckRequiresExplicitRef(t *testing.T) {
	root := t.TempDir()
	command := newDeliveryCheckCommand(&root)
	command.SetArgs([]string{"FR-1"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "--ref is required") {
		t.Fatalf("delivery check error = %v, want explicit-ref error", err)
	}
}
