// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// hallCatalog has a list of machines whose button stops one, named in at most ten characters.
func hallCatalog(t *testing.T) *Registry {
	t.Helper()
	input := func(field string) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{field: map[string]any{"type": "string", "maxLength": 10.0}}}
	}
	reg, err := NewRegistry(CapabilityDef{
		ID: "hall.list", Version: "1", Description: "Lists machines.", Kind: KindQuery, RetrySafe: true, InputSchema: input("hall"),
		Outputs: []string{"machines"}, Outcome: &Outcome{Field: "machines", Op: "exists"},
		Presents: &Presentation{Widget: WidgetList, From: "machines", Title: "name", Status: "state", Actions: []WidgetAction{
			{ID: "stop", Icon: "stop", Capability: "hall.stop", Input: map[string]string{"machine": "name"}, When: []string{"RUNNING"}},
		}},
	}, CapabilityDef{
		ID: "hall.stop", Version: "1", Description: "Stops a machine.", Kind: KindAction, Approval: AskUnattended, RetrySafe: true, InputSchema: input("machine"),
		Outputs: []string{"state", "since"}, Outcome: &Outcome{Field: "state", Op: "equals", Value: json.RawMessage(`"STOPPED"`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func stopPress(machine string) Press {
	return Press{Capability: "hall.stop", Input: json.RawMessage(`{"machine":"` + machine + `"}`), Title: machine}
}

var hallB = WidgetSource{Capability: "hall.list", Input: json.RawMessage(`{"hall":"B"}`), Buttons: []string{"hall.stop", "hall.stop"}}

// A press is planned from what the button does: its capability with the input of its item, which records the field its outcome reads, and
// then the widget's capability with the input it was read with.
func TestAPressIsPlannedFromWhatTheButtonDoes(t *testing.T) {
	cat := hallCatalog(t)
	p, ok := ProposePress(cat, stopPress("Lathe 2"), &hallB)
	if !ok || len(p.Steps) != 2 || p.Goal.Statement != "Lathe 2" {
		t.Fatalf("the plan of a press: %+v", p)
	}
	press, show := p.Steps[0], p.Steps[1]
	if press.Capability != "hall.stop" || string(press.Input) != `{"machine":"Lathe 2"}` || fmt.Sprint(press.Produces) != "map[press.state:state]" ||
		show.Capability != "hall.list" || string(show.Input) != `{"hall":"B"}` || fmt.Sprint(show.DependsOn) != "[press]" || fmt.Sprint(show.Produces) != "map[show_again.machines:machines]" {
		t.Errorf("the steps: %+v %+v", press, show)
	}
	c := p.Goal.SuccessCriteria
	if len(c) != 1 || c[0].Fact != "press.state" || c[0].Op != "equals" || string(c[0].Value) != `"STOPPED"` {
		t.Errorf("the criterion: %+v", c)
	}
	if _, err := Admit(t.Context(), "acct", p, cat, allowAllPolicy{}); err != nil {
		t.Errorf("the plan of a press is not admitted: %v", err)
	}
	if _, ok := ProposePress(cat, Press{Capability: "hall.gone"}, &hallB); ok {
		t.Error("a press of a capability that is not in the catalogue was planned")
	}
	for name, shown := range map[string]*WidgetSource{"gone": {Capability: "gone.list"}, "without a widget": {Capability: "hall.stop"}, "nobody's": nil} {
		if q, ok := ProposePress(cat, stopPress("x"), shown); !ok || len(q.Steps) != 1 {
			t.Errorf("with a widget that is %s: %+v", name, q)
		}
	}
}

// A plan that code writes is held to the contract of the capability as a planned one is: what breaks it is refused before anything is sent.
func TestAdmissionRefusesAnInputThatBreaksTheContract(t *testing.T) {
	cat := hallCatalog(t)
	p, _ := ProposePress(cat, stopPress("a name that is too long"), &hallB)
	_, err := Admit(t.Context(), "acct", p, cat, allowAllPolicy{})
	broken, ok := errors.AsType[*ValidationError](err)
	if !ok || len(broken.Issues) != 1 || broken.Issues[0].Code != CodeInput || broken.Issues[0].Path != "steps[0].input/machine" || broken.Issues[0].Detail == "" {
		t.Fatalf("a press whose input is too long: %v", err)
	}
	p, _ = ProposePress(cat, Press{Capability: "hall.stop", Input: json.RawMessage(`{"engine":"x"}`), Title: "x"}, nil)
	if _, err := Admit(t.Context(), "acct", p, cat, allowAllPolicy{}); err == nil {
		t.Error("a press with a field the capability does not have is admitted")
	}
}

// An item with a long title is still a goal: its words are cut at the end of a character, and the input is not touched.
func TestTheGoalOfAPressIsCutToWhatAStatementHolds(t *testing.T) {
	p, _ := ProposePress(hallCatalog(t), Press{Capability: "hall.stop", Input: json.RawMessage(`{"machine":"x"}`), Title: strings.Repeat("ü€", 400)}, nil)
	if s := p.Goal.Statement; len(s) > maxStatement || len(s) < maxStatement-3 || !utf8.ValidString(s) {
		t.Errorf("the statement has %d bytes, valid %v", len(s), utf8.ValidString(s))
	}
	if _, err := Admit(t.Context(), "acct", p, hallCatalog(t), allowAllPolicy{}); err != nil {
		t.Errorf("a press of an item with a long title: %v", err)
	}
}

// A plan whose step does what a widget's button does reads the first such widget again after that step, unless it reads it already, is
// full, or reads one again already.
func TestAPlanThatDoesWhatAButtonDoesReadsTheWidgetAgain(t *testing.T) {
	cat := hallCatalog(t)
	stop := ProposedStep{Key: "s", Capability: "hall.stop"}
	shown := []WidgetSource{{Capability: "unrelated.list", Buttons: []string{"unrelated.go"}}, hallB, {Capability: "hall.list", Buttons: []string{"hall.stop"}}}
	given := Proposal{Steps: []ProposedStep{stop}}
	p := given.ReadingAgain(cat, shown)
	if len(p.Steps) != 2 || p.Steps[1].Key != RefreshStep || p.Steps[1].Capability != "hall.list" || fmt.Sprint(p.Steps[1].DependsOn) != "[s]" || string(p.Steps[1].Input) != `{"hall":"B"}` {
		t.Fatalf("the plan %+v, want the hall read again after the stop", p.Steps)
	}
	if len(given.Steps) != 1 {
		t.Error("the plan that was given is changed")
	}
	for name, steps := range map[string][]ProposedStep{
		"reads it already": {stop, {Key: "l", Capability: "hall.list"}},
		"is full":          {stop, {Key: "a", Capability: "x"}, {Key: "b", Capability: "y"}},
		"reads one again":  {stop, {Key: RefreshStep, Capability: "other.list"}},
		"does no button's": {{Key: "a", Capability: "hall.other"}},
	} {
		if got := (Proposal{Steps: steps}).ReadingAgain(cat, shown); len(got.Steps) != len(steps) {
			t.Errorf("a plan that %s got %+v", name, got.Steps)
		}
	}
	if q, had := p.WithoutReadingAgain(); !had || len(q.Steps) != 1 || q.Steps[0].Key != "s" {
		t.Errorf("without the step that reads again: %+v %v", q.Steps, had)
	}
	if _, had := given.WithoutReadingAgain(); had {
		t.Error("a plan that reads nothing again is said to")
	}
}

// A widget that a plan reads before the change is read again after it, and the plan of a revision has room for the steps of a revision and
// names the step after the revision: the step of an earlier plan was done before the change, or was cancelled.
func TestARevisedPlanReadsTheWidgetAfterTheChange(t *testing.T) {
	cat := hallCatalog(t)
	stop, list := ProposedStep{Key: "s", Capability: "hall.stop"}, ProposedStep{Key: "l", Capability: "hall.list"}
	shown := []WidgetSource{hallB}
	if p := (Proposal{Steps: []ProposedStep{list, stop}}).ReadingAgain(cat, shown); len(p.Steps) != 3 || p.Steps[2].Key != RefreshStep {
		t.Errorf("a first plan that reads the widget before the change: %+v", p.Steps)
	}
	before := ProposedStep{Key: RefreshStep, Capability: "hall.list"}
	p := Proposal{Steps: []ProposedStep{stop, before, {Key: "s2", Capability: "hall.stop"}}}.ReadingAgainRevised(cat, shown, 2)
	if len(p.Steps) != 4 || p.Steps[3].Key != RefreshStep+"_2" || fmt.Sprint(p.Steps[3].DependsOn) != "[s s2]" {
		t.Fatalf("the plan of a revision: %+v, want the widget read once more after both", p.Steps)
	}
	if again := p.ReadingAgainRevised(cat, shown, 2); len(again.Steps) != 4 {
		t.Errorf("the widget is read twice: %+v", again.Steps)
	}
	if q, had := p.WithoutReadingAgain(); !had || len(q.Steps) != 3 {
		t.Errorf("without the step of the revision: %+v %v", q.Steps, had)
	}
	full := Proposal{Steps: []ProposedStep{stop, {Key: "a", Capability: "x"}, {Key: "b", Capability: "x"}, {Key: "c", Capability: "x"}, {Key: "d", Capability: "x"}, {Key: "e", Capability: "x"}}}
	if got := full.ReadingAgainRevised(cat, shown, 2); len(got.Steps) != MaxRevisedSteps {
		t.Errorf("a full plan got a step more: %+v", got.Steps)
	}
	if got := (Proposal{Steps: []ProposedStep{stop, before}}).ReadingAgainRevised(cat, shown, 2); len(got.Steps) != 2 {
		t.Errorf("a revision after which the widget is read already: %+v", got.Steps)
	}
}
