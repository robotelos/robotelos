// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"testing"

	"go.uber.org/goleak"
)

// A leaked goroutine after the whole suite means a server, client or transport
// was not closed. See docs/architecture/fault-injection-strategy.md, section 8.
func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }
