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
		StopHeldByOther:      {"came in between", "nothing was changed"},
		StopUnmet:            {"did what was planned", "did not reach"},
		// The stops of goals that are achieved over time (epic #592).
		StopWatchEnded:        {"stopped watching", "end of the time"},
		StopMissed:            {"time for it had passed", "did not do it"},
		StopUnobservable:      {"could not read it", "nothing was changed"},
		StopStandingOverlap:   {"skipped this round", "still running"},
		StopStandingFull:      {"skipped this round", "too much work"},
		StopStandingBudget:    {"paused", "used up"},
		StopStandingLate:      {"skipped this round", "too late"},
		StopStandingFailed:    {"paused this schedule", "did not work"},
		StopStandingLimit:     {"skipped this round", "as often as you allowed"},
		StopApprovalWithdrawn: {"permission", "nothing was sent"},
		StopCapabilityChanged: {"changed since i planned it", "nothing was sent"},
		StopFrozen:            {"did not change", "nothing was changed"},
		StopQuarantined:       {"paused", "someone needs to look"},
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

// A cancellation that the provider refused, with its evidence that nothing was done (design-cancel-with-approval.md, 3.8): the run's own
// cancel, or an earlier one that holds a rebooking back. The sentence says only that the provider refused the cancellation, that it was not
// carried out and that the earlier booking is therefore not released. It never says that nothing was done or that the booking still exists
// (the provider was not asked about the booking), never names an id and never offers to try again.
func TestARefusedCancellationIsToldAsNotCarriedOutAndTheBookingAsNotReleased(t *testing.T) {
	refused := stopped(StopRefused)[1]
	refused.Data[DataCancelRefused] = true
	text, ok := StoppedFallback(refused)
	if !ok {
		t.Fatal("a refused cancellation must have a sentence")
	}
	lower := strings.ToLower(text)
	for _, w := range []string{"cancellation", "refused", "not carried out", "not released"} {
		if !strings.Contains(lower, w) {
			t.Errorf("%q should say %q", text, w)
		}
	}
	for _, bad := range []string{"nothing was done", "nothing", "still exists", "still there", "try again", "again"} {
		if strings.Contains(lower, bad) {
			t.Errorf("%q must not say %q", text, bad)
		}
	}
	if len(Guard(text, refused)) != 0 {
		t.Errorf("the sentence shows an identifier: %q", text)
	}
	// What was already done is still said, and not undone in words.
	withEffect := stopped(StopRefused, map[string]any{"what": "Reserves a table"})[1]
	withEffect.Data[DataCancelRefused] = true
	if text, _ := StoppedFallback(withEffect); !strings.Contains(text, "already") || !strings.Contains(strings.ToLower(text), "not carried out") {
		t.Errorf("a refused cancellation after an effect: %q", text)
	}
	// Without the evidence a held rebooking is an outcome that is not known: the sentence does not change.
	text, _ = StoppedFallback(stopped(StopUncertain)[1])
	if !strings.Contains(text, "not sure whether") || strings.Contains(strings.ToLower(text), "nothing") {
		t.Errorf("an unclear cancellation: %q", text)
	}
	// The mark is read only with REFUSED: another reason keeps its own words.
	uncertain := stopped(StopUncertain)[1]
	uncertain.Data[DataCancelRefused] = true
	if text, _ := StoppedFallback(uncertain); strings.Contains(strings.ToLower(text), "refused") {
		t.Errorf("UNCERTAIN with the mark says %q", text)
	}
}

// The model is offered the same words: a refused cancellation is a work.stopped fact, asserted WORK_STOPPED.
func TestARefusedCancellationIsSaidOnItsStoppedFact(t *testing.T) {
	facts := stopped(StopRefused)
	facts[1].Data[DataCancelRefused] = true
	say := `{"text":"The restaurant refused the cancellation, so it was not carried out and your earlier booking is not released.","asserts":[{"kind":"WORK_STOPPED","fact":"f2"}]}`
	n := &Narrator{Model: &model{answers: []any{say}}}
	if _, err := n.Compose(context.Background(), Input{Facts: facts}); err != nil {
		t.Errorf("a refused cancellation on its fact: %v", err)
	}
}

// A step refused because another request came in between and relies on the same thing (design-cancel-with-approval.md, 3.7) is told in
// neutral words: nothing was changed and something came in between. No id, no name of the step, no offer and no new question.
func TestAStepHeldByAnotherRequestIsToldNeutrally(t *testing.T) {
	f := stopped(StopHeldByOther)[1]
	text, ok := StoppedFallback(f)
	if !ok {
		t.Fatal("a step held by another request must have a sentence")
	}
	lower := strings.ToLower(text)
	for _, w := range []string{"came in between", "nothing was changed"} {
		if !strings.Contains(lower, w) {
			t.Errorf("%q should say %q", text, w)
		}
	}
	for _, bad := range []string{"cancel", "book", "reservation", "try again", "again", "?", "let me know", "went wrong"} {
		if strings.Contains(lower, bad) {
			t.Errorf("%q must not say %q", text, bad)
		}
	}
	if len(Guard(text, f)) != 0 {
		t.Errorf("the sentence shows an identifier: %q", text)
	}
}

// With something already done, a step held by another request does not say that nothing was changed: it says what stays.
func TestAStepHeldByAnotherRequestAfterAnEffectSaysWhatStays(t *testing.T) {
	text, _ := StoppedFallback(stopped(StopHeldByOther, map[string]any{"what": "Sends a note"})[1])
	if !strings.Contains(text, "already") || strings.Contains(strings.ToLower(text), "nothing was changed") {
		t.Errorf("a held step after an effect: %q", text)
	}
}
