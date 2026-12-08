// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package steps

import "testing"

func opStateText(s OpState) string { return string(s) }

func TestStateConstantsAreOpStates(t *testing.T) {
	for _, s := range []OpState{StateAuthorized, StateDispatching, StateUnknown, StateSucceeded, StateFailed, StateCancelled} {
		if opStateText(s) == "" {
			t.Fatalf("empty state")
		}
	}
	if opStateText(StateUnknown) != "UNKNOWN" {
		t.Fatalf("StateUnknown = %q", StateUnknown)
	}
}
