// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
)

func TestAStoredRunKeepsThatTheCallPartWasNotRun(t *testing.T) {
	for _, notRun := range []bool{true, false} {
		if got := joinRun(splitRun(e2e.RunResult{CallNotRun: notRun})); got.CallNotRun != notRun {
			t.Errorf("call_not_run = %t, want %t", got.CallNotRun, notRun)
		}
	}
}
