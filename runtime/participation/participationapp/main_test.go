//go:build !integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"testing"

	"go.uber.org/goleak"
)

// Nothing may be left running after a test of this package.
func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }
