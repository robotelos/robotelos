// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
)

// Issue #522, part 3a: the question asked before a plan exists (the engine's planless path) cannot carry a guess, so its report never
// asks to confirm one. Its asks come from the model's clarification, which may name a missing or an invalid value only, and from the
// slots of a plan that failed, which are missing days or invalid values. A guess is asked only with a plan, by the steps that wait.

func TestAClarificationCannotAskToConfirmAGuess(t *testing.T) {
	cat := answerRegistry(t)
	c := Clarification{Missing: []Missing{{Capability: "reminder.create", Field: "at", Reason: AskConfirm}}, Questions: []string{"At 9?"}}
	if err := CheckClarification(c, cat); err == nil {
		t.Fatal("a clarification that asks to confirm a value must be refused")
	}
	for _, a := range clarifyAsks(Clarification{Missing: []Missing{
		{Capability: "reminder.create", Field: "at"},
		{Capability: "reminder.create", Field: "text", Reason: AskInvalid},
	}}) {
		if a.Reason == AskConfirm || len(a.Assumed) > 0 {
			t.Errorf("a clarification's ask carries a guess: %+v", a)
		}
	}
}

// The asks of a plan that failed are made from missing and invalid slots only: a guess offered in the input is not carried.
func TestTheAsksOfMissingAndInvalidSlotsCarryNoGuess(t *testing.T) {
	in := json.RawMessage(`{"at":"2026-11-17T09:00:00","text":"Call Anna"}`)
	for _, a := range Asks("reminder.create", []Slot{{Field: "at", Status: SlotMissing}, {Field: "text", Status: SlotInvalid}}, in) {
		if a.Reason == AskConfirm || len(a.Assumed) > 0 {
			t.Errorf("an ask of a missing or invalid slot carries a guess: %+v", a)
		}
	}
}
