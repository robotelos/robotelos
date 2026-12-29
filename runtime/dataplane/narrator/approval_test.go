// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
)

func approvalFacts() []Fact {
	return []Fact{
		{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "Book a taxi to the restaurant at 18:30"}},
		{ID: "f2", Kind: KindApprovalRequested, Data: map[string]any{
			"objective": "A taxi to the restaurant at 18:30",
			"what":      "Books a taxi to pick the user up at a time and bring them to a place.",
			"details":   map[string]any{"at": "18:30", "destination": "Luigi's"},
		}},
	}
}

func TestAnApprovalIsAskedOnlyFromItsOwnFact(t *testing.T) {
	ask := `{"text":"Shall I book the taxi to Luigi's for 18:30?","asserts":[{"kind":"ASKS_APPROVAL","fact":"f2"}]}`
	n := &Narrator{Model: &model{answers: []any{ask}}}
	if _, err := n.Compose(context.Background(), Input{Facts: approvalFacts()}); err != nil {
		t.Errorf("a question for approval with its fact: %v", err)
	}
	for name, c := range map[string]struct {
		answer string
		facts  []Fact
	}{
		"on the user's message":    {`{"text":"Shall I?","asserts":[{"kind":"ASKS_APPROVAL","fact":"f1"}]}`, approvalFacts()},
		"without an approval fact": {ask, facts},
		"a question for input":     {`{"text":"At what time?","asserts":[{"kind":"NEEDS_INPUT","fact":"f2"}]}`, approvalFacts()},
		"an accepted work on it":   {`{"text":"On it.","asserts":[{"kind":"WORK_ACCEPTED","fact":"f2"}]}`, approvalFacts()},
		"an achieved goal on it":   {`{"text":"Booked.","asserts":[{"kind":"GOAL_ACHIEVED","fact":"f2"}]}`, approvalFacts()},
	} {
		n := &Narrator{Model: &model{answers: []any{c.answer}}, Attempts: 1}
		if _, err := n.Compose(context.Background(), Input{Facts: c.facts}); !errors.Is(err, ErrRejected) {
			t.Errorf("%s: must be rejected, got %v", name, err)
		}
	}
}

// Whatever the model does, the person is asked in words that say what would be done and that a
// yes or a no is wanted.
func TestAnApprovalHasAFixedQuestionForWhenNoModelCanWriteIt(t *testing.T) {
	text, ok := Fallback(approvalFacts()[1])
	if !ok || !strings.Contains(strings.ToLower(text), "yes or no") || !strings.Contains(text, "Books a taxi") {
		t.Errorf("the question says what would be done and asks for a yes or a no: %q %v", text, ok)
	}
	if strings.Contains(text, "no longer stands") {
		t.Errorf("a question of the person's own request speaks of a report: %q", text)
	}
	reported := approvalFacts()[1]
	reported.Data = maps.Clone(reported.Data)
	reported.Data["reported_undone"] = true
	if again, _ := Fallback(reported); !strings.Contains(again, "no longer stands. I have not checked that") || !strings.Contains(again, "Books a taxi") {
		t.Errorf("a question that comes from a report says so and what would be done: %q", again)
	}
	concerns := approvalFacts()[1]
	concerns.Data = maps.Clone(concerns.Data)
	concerns.Data["made_for_it"] = []any{map[string]any{"type": "ride", "starts": "2030-06-15T18:30"}, map[string]any{"type": "reminder"}}
	concerns.Data["made_for_it_private"], concerns.Data["made_for_it_more"] = float64(2), true
	if made, _ := Fallback(concerns); !strings.Contains(made, "not changed: ride 2030-06-15T18:30, reminder, 2 that I do not name here, more. ") || !strings.Contains(made, "Books a taxi") {
		t.Errorf("a question about a thing says what was made for it: %q", made)
	}
	if len(Guard(text, approvalFacts()...)) != 0 {
		t.Errorf("the question shows an identifier: %q", text)
	}
	if _, ok := Fallback(Fact{Kind: KindWorkNone}); ok {
		t.Error("only a stopped run and an approval have a fixed sentence")
	}
	stopped, ok := Fallback(Fact{Kind: KindWorkStopped, Data: map[string]any{"reason": StopRefused}})
	if !ok || stopped == "" {
		t.Error("a stopped run keeps its sentence")
	}
}

func TestAnApprovalThatWasDeclinedOrLapsedIsSaidAsWhatItIs(t *testing.T) {
	for reason, want := range map[string][]string{
		StopDeclined: {"did not", "you"},
		StopExpired:  {"not", "answer"},
	} {
		text, ok := StoppedFallback(Fact{Kind: KindWorkStopped, Data: map[string]any{"reason": reason, "effects": []any{}}})
		if !ok || text == "" {
			t.Fatalf("%s: there must be a sentence", reason)
		}
		for _, w := range want {
			if !strings.Contains(strings.ToLower(text), w) {
				t.Errorf("%s: %q should say %q", reason, text, w)
			}
		}
	}
}

// A run that stopped because a changed fact left part of the goal unplannable is told even when no model can write the message (a stop
// never leaves the person without one), in neutral words of the same family as the work.revised sentence: no cause, no value.
func TestAStopForAChangedFactHasANeutralFixedSentence(t *testing.T) {
	f := Fact{Kind: KindWorkStopped, Data: map[string]any{"reason": StopChanged, "effects": []any{map[string]any{"what": "Reserves a table."}}}}
	text, ok := Fallback(f)
	if !ok || text == "" {
		t.Fatalf("a stop for a changed fact has a fixed sentence: %q", text)
	}
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "changed") || !strings.Contains(lower, "stop") {
		t.Errorf("it says that something changed and the work stopped: %q", text)
	}
	for _, bad := range []string{"wrong", "my side", "refused", "table", "taxi", "cancelled", "undone", "already been done"} {
		if strings.Contains(lower, bad) {
			t.Errorf("it names no cause, no value and nothing about what was done (%q): %q", bad, text)
		}
	}
}

// The fixed question for a step about a booking states the booking's facts (never an id), and without facts it does not ask.
func TestTheFixedQuestionForABookingStatesItsFactsOrDoesNotAsk(t *testing.T) {
	f := Fact{ID: "f2", Kind: KindApprovalRequested, Data: map[string]any{
		"objective": "Cancel the table", "what": "Cancels a table that was reserved earlier.", "booking": true,
		"details": map[string]any{"date": "2030-06-15", "party_size": float64(2), "restaurant_name": "Luigi's", "time": "19:00"},
	}}
	text, ok := Fallback(f)
	if !ok {
		t.Fatal("no fixed question for a booking with its facts")
	}
	for _, w := range []string{"2030-06-15", "19:00", "Luigi's", " 2", "yes or no"} {
		if !strings.Contains(text, w) {
			t.Errorf("%q does not say %q", text, w)
		}
	}
	f.Data["details"] = map[string]any{}
	if text, ok := Fallback(f); ok {
		t.Errorf("a booking without facts is asked about: %q", text)
	}
	plain := approvalFacts()[1]
	if text, _ := Fallback(plain); strings.Contains(text, "18:30") {
		t.Errorf("a step that is not about a booking changed its fixed question: %q", text)
	}
}

// A run that used up its budget (robotelos/robotelos#771) is told in plain words: not finished, no code, no number, no fault.
func TestASpentBudgetHasItsOwnFixedSentence(t *testing.T) {
	text, ok := StoppedFallback(Fact{Kind: KindWorkStopped, Data: map[string]any{"reason": StopBudgetSpent, "effects": []any{}}})
	if !ok || !strings.Contains(text, "before it was finished") || strings.Contains(text, StopBudgetSpent) || strings.Contains(text, "wrong") {
		t.Errorf("the fixed sentence is %q, %v", text, ok)
	}
}
