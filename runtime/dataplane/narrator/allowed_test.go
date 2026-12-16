// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// Every kind that needs lists is offered for each fact kind it accepts: a kind left out of the
// ordered list could never be offered, and this fails for it.
func TestEveryAssertKindIsOfferedForEachFactKindItAccepts(t *testing.T) {
	for kind, factKinds := range needs {
		for _, fk := range factKinds {
			got := AllowedAsserts([]Fact{{ID: "f1", Kind: fk}})
			if !slices.Contains(got, kind) {
				t.Errorf("a %s fact must offer %s, got %v", fk, kind, got)
			}
		}
	}
}

func TestAllowedAssertsOffersOnlyWhatTheFactsSupport(t *testing.T) {
	msg := Fact{ID: "f1", Kind: KindUserMessage}
	ask := Fact{ID: "f2", Kind: KindPlanNeedsInput}
	for _, tc := range []struct {
		name  string
		facts []Fact
		want  []string
	}{
		{"a user message alone offers only a reply", []Fact{msg}, []string{AssertReply}},
		{"a missing value beside the message offers the question", []Fact{msg, ask}, []string{AssertReply, AssertNeedsInput}},
		{"no facts offer nothing", nil, []string{}},
		{"an unknown fact kind offers nothing", []Fact{{ID: "f1", Kind: "something.else"}}, []string{}},
		{"two facts of one kind offer it once", []Fact{msg, {ID: "f3", Kind: KindUserAct}, {ID: "f4", Kind: KindUserMessage}}, []string{AssertReply}},
		{"a step and a plan offer progress once", []Fact{{ID: "f1", Kind: KindProgressStep}, {ID: "f2", Kind: KindProgressPlan}}, []string{AssertProgress}},
	} {
		got := AllowedAsserts(tc.facts)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	if slices.Contains(AllowedAsserts([]Fact{msg}), AssertNeedsInput) {
		t.Error("without a plan.needs_input fact the question must not be offered")
	}
}

// The order is fixed, whatever the order of the facts: the list becomes part of a schema whose digest
// must not change between equal requests.
func TestAllowedAssertsHasOneOrderForShuffledFacts(t *testing.T) {
	facts := []Fact{
		{ID: "f1", Kind: KindUserMessage},
		{ID: "f2", Kind: KindWorkCancelled},
		{ID: "f3", Kind: KindGoalAchieved},
		{ID: "f4", Kind: KindPlanBlocked},
		{ID: "f5", Kind: KindWorkAccepted},
	}
	want := AllowedAsserts(facts)
	if len(want) != 5 {
		t.Fatalf("five facts of five kinds offer five kinds: %v", want)
	}
	for range 20 {
		shuffled := slices.Clone(facts)
		slices.Reverse(shuffled)
		shuffled[0], shuffled[2] = shuffled[2], shuffled[0]
		if got := AllowedAsserts(shuffled); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		facts = shuffled
	}
}

// Facts that allow no kind are rejected before the model is asked: a schema with no kind could not be met.
func TestComposeRejectsFactsThatAllowNoKindWithoutAskingTheModel(t *testing.T) {
	m := &model{answers: []any{good}}
	_, err := (&Narrator{Model: m}).Compose(context.Background(), Input{Facts: []Fact{{ID: "f1", Kind: "something.else"}}})
	if !errors.Is(err, ErrRejected) || m.calls != 0 {
		t.Fatalf("%v after %d calls", err, m.calls)
	}
}
