// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func stopped(reason string, effects ...any) []Fact {
	if effects == nil {
		effects = []any{}
	}
	return []Fact{
		{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "Book a table for two"}},
		{ID: "f2", Kind: KindWorkStopped, Data: map[string]any{"objective": "A table for two", "reason": reason, "effects": effects}},
	}
}

func TestAStoppedRunNeedsItsOwnFactToBeSaid(t *testing.T) {
	say := `{"text":"I could not book it: the restaurant refused, and nothing is booked.","asserts":[{"kind":"WORK_STOPPED","fact":"f2"}]}`
	n := &Narrator{Model: &model{answers: []any{say}}}
	if _, err := n.Compose(context.Background(), Input{Facts: stopped(StopRefused)}); err != nil {
		t.Errorf("a stopped run with its fact: %v", err)
	}
	for name, c := range map[string]struct {
		answer string
		facts  []Fact
	}{
		"on the user's message":  {`{"text":"Stopped.","asserts":[{"kind":"WORK_STOPPED","fact":"f1"}]}`, stopped(StopRefused)},
		"without a stopped fact": {say, facts},
		"a cancel on that fact":  {`{"text":"Stopped as you asked.","asserts":[{"kind":"CANCELLED","fact":"f2"}]}`, stopped(StopRefused)},
		"a refusal on that fact": {`{"text":"I cannot do that.","asserts":[{"kind":"CANNOT_DO","fact":"f2"}]}`, stopped(StopRefused)},
		"an achieved goal on it": {`{"text":"Done.","asserts":[{"kind":"GOAL_ACHIEVED","fact":"f2"}]}`, stopped(StopRefused)},
	} {
		n := &Narrator{Model: &model{answers: []any{c.answer}}, Attempts: 1}
		if _, err := n.Compose(context.Background(), Input{Facts: c.facts}); !errors.Is(err, ErrRejected) {
			t.Errorf("%s: must be rejected, got %v", name, err)
		}
	}
}

// When the model cannot write the message, a run that stopped is still reported: with a fixed
// sentence for the reason that says no more than the reason does.
func TestAStoppedRunHasAFixedSentenceForEveryReasonThatSaysNoMoreThanItShould(t *testing.T) {
	for reason, want := range map[string][]string{
		StopRefused:          {"refused", "nothing"},
		StopUncertain:        {"not sure", "not repeat"},
		StopNotAllowed:       {"not allowed"},
		StopInternal:         {"went wrong"},
		StopBookingUnknown:   {"no booking", "did not"},
		StopBookingAmbiguous: {"more than one booking", "did not"},
		StopBookingChanged:   {"can no longer be cancelled", "not cancelled"},
		StopUnmet:            {"did what was planned", "did not reach"},
	} {
		text, ok := StoppedFallback(stopped(reason)[1])
		if !ok || text == "" {
			t.Fatalf("%s: there must be a sentence", reason)
		}
		for _, w := range want {
			if !strings.Contains(strings.ToLower(text), w) {
				t.Errorf("%s: %q should say %q", reason, text, w)
			}
		}
		if len(Guard(text, stopped(reason)...)) != 0 {
			t.Errorf("%s: the sentence shows an identifier: %q", reason, text)
		}
		for _, bad := range []string{"success", "booked and", "done", "completed"} {
			if reason != StopRefused && strings.Contains(strings.ToLower(text), bad) {
				t.Errorf("%s: %q claims %q", reason, text, bad)
			}
		}
	}
	// Something that already happened is said, and never undone in words.
	text, _ := StoppedFallback(stopped(StopRefused, map[string]any{"what": "Reserves a table"})[1])
	if !strings.Contains(text, "already") || strings.Contains(strings.ToLower(text), "nothing is") {
		t.Errorf("an effect that took place is said and \"nothing\" is not: %q", text)
	}
	// Criteria that were not met are neither a refusal nor a fault of ours (robotelos/robotelos#293), with or without effects.
	for _, effects := range [][]any{nil, {map[string]any{"what": "Reserves a table"}}} {
		text, _ := StoppedFallback(stopped(StopUnmet, effects...)[1])
		for _, bad := range []string{"refused", "failed", "went wrong"} {
			if strings.Contains(strings.ToLower(text), bad) {
				t.Errorf("UNMET: %q must not say %q", text, bad)
			}
		}
	}
	if _, ok := StoppedFallback(Fact{Kind: KindWorkNone}); ok {
		t.Error("only a stopped fact has a sentence")
	}
	if text, _ := StoppedFallback(Fact{Kind: KindWorkStopped, Data: map[string]any{"reason": "SOMETHING_NEW"}}); text == "" {
		t.Error("a reason this code does not know still gets a sentence")
	}
}
