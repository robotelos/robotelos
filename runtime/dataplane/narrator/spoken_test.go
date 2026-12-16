// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// A spoken yes that did not follow a question heard in full approves nothing (robotelos/robotelos#522): the question is asked again, or
// the person is told that nothing was approved, so the message that carries it is required to assert it. A message that leaves it out is
// rejected and written again with the reason; one that still leaves it out fails.

var spokenFacts = []Fact{
	{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "yes"}},
	{ID: "v1", Kind: KindSpokenYesGaveUp, Data: map[string]any{}},
}

const (
	spokenReplyOnly = `{"text":"Okay.","asserts":[{"kind":"REPLY","fact":"f1"}]}`
	spokenTold      = `{"text":"Nothing was approved.","asserts":[{"kind":"SPOKEN_YES_GAVE_UP","fact":"v1"}]}`
)

func TestTheSpokenYesFactsOfferTheirOwnAsserts(t *testing.T) {
	if got := AllowedAsserts([]Fact{{ID: "v1", Kind: KindSpokenYesGaveUp}}); !slices.Equal(got, []string{AssertSpokenYesGaveUp}) {
		t.Errorf("a spoken yes given up on offers %v, want only %s", got, AssertSpokenYesGaveUp)
	}
	if got := AllowedAsserts([]Fact{{ID: "q1", Kind: KindApprovalAskedAgain}}); !slices.Equal(got, []string{AssertAsksApprovalAgain}) {
		t.Errorf("a question asked again offers %v, want only %s", got, AssertAsksApprovalAgain)
	}
	// The question asked again is written by a model, never by a fixed sentence.
	if text, ok := Fallback(Fact{ID: "q1", Kind: KindApprovalAskedAgain, Data: map[string]any{"what": "book a taxi"}}); ok {
		t.Errorf("the question asked again has a fixed sentence: %q", text)
	}
}

func TestAMessageWithoutARequiredAssertIsWrittenAgainWithTheReason(t *testing.T) {
	m := &model{answers: []any{spokenReplyOnly, spokenTold}}
	msg, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: spokenFacts, Require: []string{AssertSpokenYesGaveUp}})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if msg.Attempts != 2 || !strings.Contains(msg.Text, "Nothing was approved") {
		t.Errorf("the second, complete message is taken: %+v", msg)
	}
	if len(m.reqs) != 2 || !strings.Contains(m.reqs[1].Feedback, AssertSpokenYesGaveUp) {
		t.Errorf("the retry names the missing assert: %+v", m.reqs)
	}
}

func TestAMessageThatNeverMakesARequiredAssertFailsTheTurn(t *testing.T) {
	m := &model{answers: []any{spokenReplyOnly}}
	_, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: spokenFacts, Require: []string{AssertSpokenYesGaveUp}})
	if !errors.Is(err, ErrRejected) || m.calls != 3 {
		t.Fatalf("Compose = %v after %d calls, want ErrRejected after 3", err, m.calls)
	}
}

func TestARequiredAssertTheFactsCannotSupportIsRejectedWithoutAskingTheModel(t *testing.T) {
	m := &model{answers: []any{good}}
	_, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: facts, Require: []string{AssertAsksApprovalAgain}})
	if !errors.Is(err, ErrRejected) || m.calls != 0 {
		t.Fatalf("Compose = %v after %d calls, want ErrRejected before any call", err, m.calls)
	}
}

// A spoken answer that took no guess after its question was asked as often as allowed (robotelos/robotelos#522, part 3b) is told with
// its own fact and assert, and has no fixed sentence.
func TestTheSpokenGuessGaveUpFactOffersItsOwnAssert(t *testing.T) {
	if got := AllowedAsserts([]Fact{{ID: "v2", Kind: KindGuessSpokenGaveUp}}); !slices.Equal(got, []string{AssertGuessSpokenGaveUp}) {
		t.Errorf("a spoken guess given up on offers %v, want only %s", got, AssertGuessSpokenGaveUp)
	}
	if text, ok := Fallback(Fact{ID: "v2", Kind: KindGuessSpokenGaveUp}); ok {
		t.Errorf("a spoken guess given up on has a fixed sentence: %q", text)
	}
}
