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

// A spoken yes approves nothing (robotelos/robotelos#522): the person must be told, so the message that carries the refusal is required
// to assert it. A message that leaves it out is rejected and written again with the reason; one that still leaves it out fails.

var spokenFacts = []Fact{
	{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "yes"}},
	{ID: "v1", Kind: KindSpokenYesRefused, Data: map[string]any{}},
}

const (
	spokenReplyOnly = `{"text":"Okay.","asserts":[{"kind":"REPLY","fact":"f1"}]}`
	spokenTold      = `{"text":"Nothing was approved: please type your yes.","asserts":[{"kind":"SPOKEN_YES_REFUSED","fact":"v1"}]}`
)

func TestTheSpokenYesFactOffersItsOwnAssert(t *testing.T) {
	if got := AllowedAsserts([]Fact{{ID: "v1", Kind: KindSpokenYesRefused}}); !slices.Equal(got, []string{AssertSpokenYesRefused}) {
		t.Errorf("a refused spoken yes offers %v, want only %s", got, AssertSpokenYesRefused)
	}
}

func TestAMessageWithoutARequiredAssertIsWrittenAgainWithTheReason(t *testing.T) {
	m := &model{answers: []any{spokenReplyOnly, spokenTold}}
	msg, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: spokenFacts, Require: []string{AssertSpokenYesRefused}})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if msg.Attempts != 2 || !strings.Contains(msg.Text, "type") {
		t.Errorf("the second, complete message is taken: %+v", msg)
	}
	if len(m.reqs) != 2 || !strings.Contains(m.reqs[1].Feedback, AssertSpokenYesRefused) {
		t.Errorf("the retry names the missing assert: %+v", m.reqs)
	}
}

func TestAMessageThatNeverMakesARequiredAssertFailsTheTurn(t *testing.T) {
	m := &model{answers: []any{spokenReplyOnly}}
	_, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: spokenFacts, Require: []string{AssertSpokenYesRefused}})
	if !errors.Is(err, ErrRejected) || m.calls != 3 {
		t.Fatalf("Compose = %v after %d calls, want ErrRejected after 3", err, m.calls)
	}
}

func TestARequiredAssertTheFactsCannotSupportIsRejectedWithoutAskingTheModel(t *testing.T) {
	m := &model{answers: []any{good}}
	_, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: facts, Require: []string{AssertSpokenYesRefused}})
	if !errors.Is(err, ErrRejected) || m.calls != 0 {
		t.Fatalf("Compose = %v after %d calls, want ErrRejected before any call", err, m.calls)
	}
}
