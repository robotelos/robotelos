//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// Run is platformtest.Run for test binaries outside runtime/ that cannot import it: one PostgreSQL container for the
// whole binary. Call it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(stack.Run(m)) }
func Run(m *testing.M) int { return platformtest.Run(m) }
