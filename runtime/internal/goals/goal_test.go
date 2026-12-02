// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)

func reserved() []Criterion {
	return []Criterion{{Key: "reserved", Fact: "reservation.status", Op: OpEquals, Value: json.RawMessage(`"confirmed"`)}}
}

func TestEvaluateIsThreeValuedAndUnknownNeverBecomesFalse(t *testing.T) {
	c := reserved()
	cases := []struct {
		name  string
		facts map[string]json.RawMessage
		want  Truth
	}{
		{"not observed", nil, Unknown},
		{"other fact only", map[string]json.RawMessage{"other": json.RawMessage(`1`)}, Unknown},
		{"different value", map[string]json.RawMessage{"reservation.status": json.RawMessage(`"pending"`)}, False},
		{"match", map[string]json.RawMessage{"reservation.status": json.RawMessage(`"confirmed"`)}, True},
		{"match despite spelling", map[string]json.RawMessage{"reservation.status": json.RawMessage(` "confirmed" `)}, True},
	}
	for _, tc := range cases {
		got := Evaluate(c, tc.facts)
		if got.Results[0].Truth != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got.Results[0].Truth, tc.want)
		}
		if got.Satisfied() != (tc.want == True) {
			t.Errorf("%s: Satisfied() = %v", tc.name, got.Satisfied())
		}
	}
	if (Evaluation{}).Satisfied() {
		t.Error("an empty evaluation must not count as satisfied")
	}
}

func TestExistsAndObjectEquality(t *testing.T) {
	c := []Criterion{
		{Key: "has", Fact: "a", Op: OpExists},
		{Key: "obj", Fact: "b", Op: OpEquals, Value: json.RawMessage(`{"x":1,"y":2}`)},
	}
	got := Evaluate(c, map[string]json.RawMessage{"a": json.RawMessage(`null`), "b": json.RawMessage(`{"y":2, "x":1}`)})
	if !got.Satisfied() {
		t.Fatalf("%+v", got)
	}
}

func TestGoalLifecycleNeedsEvidenceToBeAchieved(t *testing.T) {
	g, ev, err := Propose(ProposeInput{ID: "g1", AccountID: "a", ConversationID: "c", Objective: "Reserve a table", Criteria: reserved(), Now: t0})
	if err != nil || g.Status != Proposed || len(ev) != 1 || ev[0].Type != EventProposed {
		t.Fatalf("propose: %+v %+v %v", g, ev, err)
	}
	if _, _, err := g.Achieve(Evaluate(g.Criteria, nil), t0); !errors.Is(err, ErrWrongStatus) {
		t.Fatalf("a proposed goal cannot be achieved: %v", err)
	}
	g, ev, err = g.Activate(t0)
	if err != nil || g.Status != Active || g.Revision != 2 || ev[0].Type != EventActivated {
		t.Fatalf("activate: %+v %+v %v", g, ev, err)
	}
	if _, _, err := g.Activate(t0); !errors.Is(err, ErrWrongStatus) {
		t.Fatalf("activate twice: %v", err)
	}
	open := Evaluate(g.Criteria, map[string]json.RawMessage{"reservation.status": json.RawMessage(`"pending"`)})
	if _, _, err := g.Achieve(open, t0); !errors.Is(err, ErrNotSatisfied) {
		t.Fatalf("achieve without evidence: %v", err)
	}
	done := Evaluate(g.Criteria, map[string]json.RawMessage{"reservation.status": json.RawMessage(`"confirmed"`)})
	g, ev, err = g.Achieve(done, t0)
	if err != nil || g.Status != Achieved || g.Revision != 3 || g.DefinitionRevision != 1 || ev[0].Type != EventAchieved {
		t.Fatalf("achieve: %+v %+v %v", g, ev, err)
	}
}

func TestProposeRejectsBadInput(t *testing.T) {
	base := ProposeInput{ID: "g", AccountID: "a", ConversationID: "c", Objective: "x", Criteria: reserved(), Now: t0}
	bad := map[string]func(*ProposeInput){
		"no id":                func(p *ProposeInput) { p.ID = "" },
		"blank objective":      func(p *ProposeInput) { p.Objective = "  " },
		"no criteria":          func(p *ProposeInput) { p.Criteria = nil },
		"bad key":              func(p *ProposeInput) { p.Criteria = []Criterion{{Key: "Bad Key", Fact: "f", Op: OpExists}} },
		"unknown operator":     func(p *ProposeInput) { p.Criteria = []Criterion{{Key: "k", Fact: "f", Op: "gt"}} },
		"equals without value": func(p *ProposeInput) { p.Criteria = []Criterion{{Key: "k", Fact: "f", Op: OpEquals}} },
		"duplicate key": func(p *ProposeInput) {
			p.Criteria = []Criterion{{Key: "k", Fact: "f", Op: OpExists}, {Key: "k", Fact: "g", Op: OpExists}}
		},
	}
	for name, mutate := range bad {
		in := base
		mutate(&in)
		if _, _, err := Propose(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}
