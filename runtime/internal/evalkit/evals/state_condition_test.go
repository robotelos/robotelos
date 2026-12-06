// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func stateSpec(when string) []byte {
	return specJSON(`{"say":"hello","intent":"work"}`, `"branches":[{"id":"b","when":`+when+`,"then":{"say":"four","intent":"answer"},"required":true}],`)
}

// A branch can wait for the inside of the system: a question is open, the goal is achieved. The words of the agent do not tell that
// (a model asks in its own words), the inspection does.
func TestABranchCanWaitForAStateOfTheSystem(t *testing.T) {
	s, err := evals.Decode(stateSpec(`{"state":{"key":"waits_input_open","at_least":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	u := evals.NewScriptedUser(s)
	if _, _, ok := u.Next(nil); !ok {
		t.Fatal("the start is said")
	}
	if !u.AwaitsState() {
		t.Fatal("an unfired branch with a state condition makes the user wait for the state")
	}
	if _, _, ok := u.Next(evals.Transcript{}); ok {
		t.Error("without a state that holds, the branch does not fire")
	}
	u.SetState(map[string]int{"waits_input_open": 0})
	if u.StateHolds() {
		t.Error("none open is not at least one open")
	}
	u.SetState(map[string]int{"waits_input_open": 1})
	if !u.StateHolds() {
		t.Fatal("one open is at least one open")
	}
	utt, id, ok := u.Next(evals.Transcript{})
	if !ok || id != "b" || utt.Say != "four" {
		t.Errorf("the branch fires once the state holds: %+v %q %v", utt, id, ok)
	}
	if u.AwaitsState() {
		t.Error("a branch that has fired is not waited for")
	}
}

// A state condition and the other conditions are all held: the state alone does not fire a branch that also names words.
func TestAStateConditionIsHeldTogetherWithTheOtherConditions(t *testing.T) {
	s, err := evals.Decode(stateSpec(`{"after_agent_message":2,"state":{"key":"goals_achieved","at_least":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	u := evals.NewScriptedUser(s)
	u.Next(nil)
	u.SetState(map[string]int{"goals_achieved": 1})
	if _, _, ok := u.Next(evals.Transcript{{Role: "agent", Text: "one"}}); ok {
		t.Error("the state holds but the second message has not come")
	}
	if _, _, ok := u.Next(evals.Transcript{{Role: "agent", Text: "one"}, {Role: "agent", Text: "two"}}); !ok {
		t.Error("both hold")
	}
}

func TestAStateConditionThatCannotHoldIsRefused(t *testing.T) {
	for name, when := range map[string]string{
		"no key":          `{"state":{"at_least":1}}`,
		"zero or less":    `{"state":{"key":"goals","at_least":0}}`,
		"negative":        `{"state":{"key":"goals","at_least":-1}}`,
		"an empty branch": `{}`,
	} {
		if _, err := evals.Decode(stateSpec(when)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
