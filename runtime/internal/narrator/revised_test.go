// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func revised() []Fact {
	return []Fact{
		{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "Book a table and a taxi"}},
		{ID: "f2", Kind: KindWorkRevised, Data: map[string]any{"objective": "A table and a way there", "reason": ReviseFact}},
	}
}

// A plan that changed because something outside changed needs its own fact to be said, and no other
// fact lets it be said.
func TestAChangedPlanNeedsItsOwnFactToBeSaid(t *testing.T) {
	say := `{"text":"Something changed on the restaurant's side, so I am planning the rest again.","asserts":[{"kind":"WORK_REVISED","fact":"f2"}]}`
	n := &Narrator{Model: &model{answers: []any{say}}}
	if _, err := n.Compose(context.Background(), Input{Facts: revised()}); err != nil {
		t.Errorf("a changed plan with its fact: %v", err)
	}
	for name, c := range map[string]struct {
		answer string
		facts  []Fact
	}{
		"on the user's message":     {`{"text":"Planning again.","asserts":[{"kind":"WORK_REVISED","fact":"f1"}]}`, revised()},
		"without a revised fact":    {say, facts},
		"a stop on that fact":       {`{"text":"I had to stop.","asserts":[{"kind":"WORK_STOPPED","fact":"f2"}]}`, revised()},
		"a done goal on that fact":  {`{"text":"All done.","asserts":[{"kind":"GOAL_ACHIEVED","fact":"f2"}]}`, revised()},
		"progress on that fact":     {`{"text":"Working on it.","asserts":[{"kind":"PROGRESS","fact":"f2"}]}`, revised()},
		"a cancel on that fact":     {`{"text":"Stopped as you asked.","asserts":[{"kind":"CANCELLED","fact":"f2"}]}`, revised()},
		"an approval on that fact":  {`{"text":"May I go ahead?","asserts":[{"kind":"ASKS_APPROVAL","fact":"f2"}]}`, revised()},
		"a refusal on that fact":    {`{"text":"I cannot do that.","asserts":[{"kind":"CANNOT_DO","fact":"f2"}]}`, revised()},
		"a missing value on it":     {`{"text":"What time?","asserts":[{"kind":"NEEDS_INPUT","fact":"f2"}]}`, revised()},
		"an acceptance on that one": {`{"text":"On it.","asserts":[{"kind":"WORK_ACCEPTED","fact":"f2"}]}`, revised()},
	} {
		n := &Narrator{Model: &model{answers: []any{c.answer}}, Attempts: 1}
		if _, err := n.Compose(context.Background(), Input{Facts: c.facts}); !errors.Is(err, ErrRejected) {
			t.Errorf("%s: must be rejected, got %v", name, err)
		}
	}
}

// When the model cannot write the message, the person still hears that the plan changed, in fixed
// words that say no more than that: not what the fact was, not what the new plan is.
func TestAChangedPlanHasAFixedSentenceThatSaysNoMoreThanThat(t *testing.T) {
	text, ok := Fallback(revised()[1])
	if !ok || text == "" {
		t.Fatal("there must be a sentence")
	}
	if !strings.Contains(strings.ToLower(text), "changed") {
		t.Errorf("it says that something changed: %q", text)
	}
	for _, bad := range []string{"table", "cancelled", "refused", "done", "booked"} {
		if strings.Contains(strings.ToLower(text), bad) {
			t.Errorf("it names what it does not know (%q): %q", bad, text)
		}
	}
	if len(Guard(text)) != 0 {
		t.Errorf("it shows no identifier: %q", text)
	}
}
