// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// The rule of a step under the stored key (design-cancel-with-approval.md, 3.7). known is true for a step of the pinned set, and for every
// step on the unpinned path. A known step in a terminal state never holds the superseding step back; a step that is open or of unknown
// outcome always does, known or not; a step outside the set holds it back unless it was cancelled before it was ever sent.
func TestHoldsUnderKey(t *testing.T) {
	for _, tc := range []struct {
		state   steps.OpState
		attempt int
		known   bool
		held    bool
	}{
		{steps.StateSucceeded, 1, true, false},
		{steps.StateFailed, 1, true, false},
		{steps.StateCancelled, 1, true, false},
		{steps.StateCancelled, 0, true, false},
		{steps.StateAuthorized, 0, true, true},  // a known step found open again: defence in depth
		{steps.StateDispatching, 1, true, true}, // likewise
		{steps.StateUnknown, 1, true, true},     // likewise
		{steps.StateSucceeded, 1, false, true},
		{steps.StateFailed, 1, false, true},
		{steps.StateCancelled, 1, false, true},
		{steps.StateCancelled, 0, false, false},
		{steps.StateAuthorized, 0, false, true},
		{steps.StateDispatching, 1, false, true},
		{steps.StateUnknown, 1, false, true},
	} {
		got, err := holdsUnderKey(keyedRow{state: tc.state, attempt: tc.attempt}, tc.known)
		if err != nil || got != tc.held {
			t.Errorf("%s attempt %d known %v: held = %v, %v; want %v", tc.state, tc.attempt, tc.known, got, err, tc.held)
		}
	}
	for _, known := range []bool{true, false} {
		if _, err := holdsUnderKey(keyedRow{state: "PAUSED"}, known); err == nil {
			t.Errorf("a state the rule does not know (known %v) gave no error", known)
		}
	}
}

// A question whose payload is not a JSON object, or has no pinned set, binds nothing at the yes; nothing is read before that is known (the
// querier is nil).
func TestCheckPinnedRowsWithoutAReadablePayloadIsBookingChanged(t *testing.T) {
	sup := taskplanner.Supersede{Capability: "slot.hold", Field: "hold_ref"}
	for _, payload := range []string{`not json`, `[1,2]`, `{"what":"w"}`, `{"` + pinnedRowsKey + `":null}`} {
		err := checkPinnedRows(t.Context(), nil, &runState{}, sup, "R1", json.RawMessage(payload))
		if !errors.Is(err, errBookingChanged) {
			t.Errorf("payload %s: err = %v, want errBookingChanged", payload, err)
		}
	}
}

// The pinned set of an approval (design-cancel-with-approval.md, 3.7) is the engine's, as the pinned resource is: withoutPin takes both out
// of what is shown, and keeps what was asked.
func TestWithoutPinTakesOutThePinAndThePinnedSet(t *testing.T) {
	payload := `{"objective":"o","what":"w","details":{"time":"19:00"},"booking":true,"` + pinnedBookingKey + `":"R1","` +
		pinnedRowsKey + `":{"key":"conv/c/aaaaaaaa/x/0123","rows":[{"run_id":"run_1","op_key":"c/aaaaaaaa/x"}]}}`
	got := string(withoutPin(payload))
	for _, hidden := range []string{pinnedBookingKey, pinnedRowsKey, "R1", "run_1", "conv/c/aaaaaaaa"} {
		if strings.Contains(got, hidden) {
			t.Errorf("the payload shows %q: %s", hidden, got)
		}
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(got), &data); err != nil || data["what"] != "w" || data["booking"] != any(true) {
		t.Errorf("what was asked was not kept: %s (%v)", got, err)
	}
	// Only the set, without the pin, is taken out too.
	if got := string(withoutPin(`{"what":"w","` + pinnedRowsKey + `":{"key":"k","rows":[]}}`)); strings.Contains(got, pinnedRowsKey) {
		t.Errorf("the set alone is shown: %s", got)
	}
}
