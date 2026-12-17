// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// A person who asks to hear an approval question again gets the whole question again (robotelos/robotelos#522): the message is written
// by a model, never by a fixed sentence, and asserts that it asks the approval again.
func TestARepeatedApprovalQuestionIsWrittenByAModelAndAsksTheApprovalAgain(t *testing.T) {
	if got := AllowedAsserts([]Fact{{ID: "q1", Kind: KindApprovalRepeated}}); !slices.Equal(got, []string{AssertAsksApprovalAgain}) {
		t.Errorf("a repeated question offers %v, want only %s", got, AssertAsksApprovalAgain)
	}
	if text, ok := Fallback(Fact{ID: "q1", Kind: KindApprovalRepeated, Data: map[string]any{"what": "book a taxi"}}); ok {
		t.Errorf("the repeated question has a fixed sentence: %q", text)
	}
}

// The prompt tells the model how to write a repeated question, and that a spoken yes given up on is told with the two ways that are
// left: to ask to hear the question again, or to agree in writing on a screen. The wording is the model's.
func TestTheNarratorPromptCoversTheRepeatAndTheWaysLeftAfterAGiveUp(t *testing.T) {
	text := prompts.Narrator().Text
	rule := func(fact string) string {
		for line := range strings.SplitSeq(text, "\n") {
			if strings.Contains(line, "An "+fact+" fact") || strings.Contains(line, "A "+fact+" fact") {
				return line
			}
		}
		return ""
	}
	if r := rule(KindApprovalRepeated); r == "" || !strings.Contains(r, "ASKS_APPROVAL_AGAIN") {
		t.Errorf("no rule for %s that declares ASKS_APPROVAL_AGAIN: %q", KindApprovalRepeated, r)
	}
	gaveUp := rule(KindSpokenYesGaveUp)
	if !strings.Contains(gaveUp, "hear the question again") || !strings.Contains(gaveUp, "in writing") || strings.Contains(gaveUp, "do not offer another way") {
		t.Errorf("the rule for %s does not offer the repeat and the written yes: %q", KindSpokenYesGaveUp, gaveUp)
	}
	if !strings.Contains(rule(KindGuessSpokenGaveUp), "hear the question again") {
		t.Errorf("the rule for %s does not mention the repeat", KindGuessSpokenGaveUp)
	}
}

// A message that should state guesses (Input.Confirm) and does not quote one is written again with the refs it lacks; the first message
// that quotes them all is taken. A model that never quotes them still gives its last message, without an error: which guesses it states
// is the caller's to judge (robotelos/robotelos#522).
var guessFacts = []Fact{
	{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "can you repeat the question?"}},
	{ID: "n2", Kind: KindPlanNeedsInput, Data: map[string]any{"ask": []any{map[string]any{"field": "time", "reason": "CONFIRM", "assumed": "18:30", "ref": "b1"}}}},
}

const (
	unquotedAsk = `{"text":"Is the time right?","asserts":[{"kind":"NEEDS_INPUT","fact":"n2"}]}`
	quotedAsk   = `{"text":"Is 18:30 right?","asserts":[{"kind":"NEEDS_INPUT","fact":"n2"}],"confirms":[{"ref":"b1","quote":"18:30"}]}`
)

func TestAMessageThatDoesNotQuoteAGuessIsWrittenAgainWithTheRef(t *testing.T) {
	m := &model{answers: []any{unquotedAsk, quotedAsk}}
	msg, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: guessFacts, Require: []string{AssertNeedsInput}, Confirm: []string{"b1"}})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if msg.Attempts != 2 || !slices.Equal(msg.QuotedRefs(), []string{"b1"}) {
		t.Errorf("the second, quoted message is taken: %+v", msg)
	}
	if len(m.reqs) != 2 || !strings.Contains(m.reqs[1].Feedback, "b1") {
		t.Errorf("the retry names the missing ref: %+v", m.reqs)
	}
}

func TestAMessageThatNeverQuotesAGuessIsStillGiven(t *testing.T) {
	m := &model{answers: []any{unquotedAsk}}
	msg, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: guessFacts, Require: []string{AssertNeedsInput}, Confirm: []string{"b1"}})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if m.calls != 3 || len(msg.QuotedRefs()) != 0 || msg.Text != "Is the time right?" {
		t.Errorf("want the last message after 3 calls, quoting nothing: %+v after %d", msg, m.calls)
	}
}
