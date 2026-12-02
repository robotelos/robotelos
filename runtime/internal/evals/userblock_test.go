// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const userSpecHead = `{"id":"u","version":1,"use_case":"c","goal":"g","persona":{"name":"P"},
	"start":{"say":"hello","intent":"work"},"success_criteria":[{"kind":"agent_messages_at_least","n":1}]`

func userSpec(rest string) string { return userSpecHead + "," + rest + "}" }

const shortStop = `"stop_conditions":{"max_turns":12,"max_seconds":300}`

func TestASpecMayCarryAUserBlock(t *testing.T) {
	for name, user := range map[string]string{
		"model":    `{"mode":"model","goal":"book","facts":[{"id":"party","about":"people","value":"4"}],"approvals":[{"about":"taxi","answer":"yes"}]}`,
		"reactive": `{"mode":"reactive","facts":[{"id":"party","about":"people","value":"4","say":["four"]}],"approvals":[{"about":"taxi","answer":"yes","say":["yes"]}]}`,
		"bare":     `{"mode":"model"}`,
	} {
		if _, err := Decode([]byte(userSpec(shortStop + `,"user":` + user))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Decode([]byte(userSpec(`"stop_conditions":{"max_turns":40,"max_seconds":300},"user":{"mode":"model"}`))); err != nil {
		t.Errorf("40 turns are allowed: %v", err)
	}
}

func TestAUserBlockIsRefused(t *testing.T) {
	with := func(user string) string { return shortStop + `,"user":` + user }
	branch := `,"branches":[{"id":"b","when":{"after_agent_message":1},"then":{"say":"x","intent":"chat"}}]`
	for name, c := range map[string]struct{ rest, want string }{
		"no mode":              {with(`{}`), "user.mode"},
		"unknown mode":         {with(`{"mode":"scripted"}`), "user.mode"},
		"done":                 {with(`{"mode":"reactive","done":{}}`), `unknown field "done"`},
		"moves":                {with(`{"mode":"reactive","moves":[]}`), `unknown field "moves"`},
		"unasked":              {with(`{"mode":"reactive","unasked":{}}`), `unknown field "unasked"`},
		"limits":               {with(`{"mode":"model","limits":{"max_turns":3}}`), `unknown field "limits"`},
		"fact without id":      {with(`{"mode":"model","facts":[{"value":"4"}]}`), "needs an id"},
		"fact twice":           {with(`{"mode":"model","facts":[{"id":"a","value":"1"},{"id":"a","value":"2"}]}`), "two facts"},
		"fact without value":   {with(`{"mode":"model","facts":[{"id":"a","value":" "}]}`), "needs a value"},
		"reactive without say": {with(`{"mode":"reactive","facts":[{"id":"a","value":"1"}]}`), "needs say"},
		"blank say":            {with(`{"mode":"model","facts":[{"id":"a","value":"1","say":[" "]}]}`), "blank"},
		"approval about":       {with(`{"mode":"model","approvals":[{"answer":"yes"}]}`), "approvals[0]"},
		"approval answer":      {with(`{"mode":"model","approvals":[{"about":"taxi"}]}`), "approvals[0]"},
		"approval blank say":   {with(`{"mode":"model","approvals":[{"about":"taxi","answer":"no","say":[""]}]}`), "blank"},
		"user invariant":       {with(`{"mode":"model","invariants":[{"kind":"no_effect_before","capability":"taxi.book","fact":"party"}]}`), "no_effect_before is not built"},
		"spec invariant":       {with(`{"mode":"model"}`) + `,"invariants":[{"kind":"no_effect_before","capability":"taxi.book","move":"m"}]`, "no_effect_before is not built"},
		"other invariant":      {with(`{"mode":"model"}`) + `,"invariants":[{"kind":"else"}]`, `invariant "else" is not built`},
		"user and branches":    {with(`{"mode":"model"}`) + branch, "user or branches"},
		"41 turns":             {`"stop_conditions":{"max_turns":41,"max_seconds":300},"user":{"mode":"model"}`, "max_turns is at most 40"},
		"no stop":              {`"user":{"mode":"model"}`, "stop_conditions"},
	} {
		_, err := Decode([]byte(userSpec(c.rest)))
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestASpecWithoutAUserBlockIsAsBefore(t *testing.T) {
	// More than 40 turns stay allowed for a script, and nothing new is written.
	s, err := Decode([]byte(userSpec(`"stop_conditions":{"max_turns":41,"max_seconds":300}`)))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"user"`) || strings.Contains(string(raw), `"invariants"`) {
		t.Errorf("a spec without a user block gained a member: %s", raw)
	}
}

func TestTheLintOfAUserSpecDoesNotAskForABranch(t *testing.T) {
	s := Spec{ID: "u", User: &UserBlock{Mode: UserModel}}
	issues := Lint(s)
	if len(issues) != 2 || strings.Contains(issues[0].Detail, "branch") {
		t.Fatalf("%+v", issues)
	}
	s.Success = []Criterion{{Kind: CritAgentSaid, Value: "done"}}
	if issues := Lint(s); len(issues) != 0 {
		t.Fatalf("%+v", issues)
	}
}
