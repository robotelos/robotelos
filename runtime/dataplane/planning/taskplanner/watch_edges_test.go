// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
	"time"
)

// The edges of the condition language of a watch and of an allowance (epic #592): what a value of the wrong kind, a path that leads
// nowhere and an operator nobody knows mean.

func TestWatchDefaultsForLatenessAndTheGapOfEvents(t *testing.T) {
	if got := (Watch{LateAfterSeconds: 5}).Late(); got != 5*time.Second {
		t.Errorf("Late = %v, want 5s", got)
	}
	if got := (Watch{}).WakeGap(); got != MinWakeGap {
		t.Errorf("a watch without a gap uses %v, want MinWakeGap", got)
	}
	if got := (Watch{GapSeconds: 3}).WakeGap(); got != 3*time.Second {
		t.Errorf("WakeGap = %v, want 3s", got)
	}
}

func TestAConditionWithAValueOfTheWrongKindIsAnIssue(t *testing.T) {
	if len((Cond{Field: "status", Op: WatchEQ, Value: json.RawMessage(`{`)}).issues(nil)) == 0 {
		t.Error("eq with a value that is no JSON must be an issue")
	}
	if len((Cond{Field: "status", Op: WatchEQ, Value: json.RawMessage(`"ok"`)}).issues(nil)) != 0 {
		t.Error("eq with a word must not be an issue")
	}
}

func TestConditionsOnValuesOfTheWrongKind(t *testing.T) {
	doc := json.RawMessage(`{"price": 10, "status": "ok", "list": [1, 2], "word": "x"}`)
	for _, c := range []struct {
		name string
		cond Cond
	}{
		{"in with a value that is no list", Cond{Field: "status", Op: WatchIn, Value: json.RawMessage(`"ok"`)}},
		{"a number compared with a word", Cond{Field: "price", Op: WatchLT, Value: json.RawMessage(`"ten"`)}},
		{"an operator nobody knows", Cond{Field: "price", Op: "about", Value: json.RawMessage(`10`)}},
		{"a path into a word", Cond{Field: "word.inside", Op: WatchExists}},
	} {
		if _, err := c.cond.holds(doc, nil); err == nil {
			t.Errorf("%s: want an error", c.name)
		}
	}
	// A position outside a list, or no position at all, leads nowhere: not there, and no error.
	for _, path := range []string{"list.5", "list.-1", "list.x"} {
		if v, found, err := pathValue(doc, path); err != nil || found || v != nil {
			t.Errorf("%s: %s %v %v, want not found", path, v, found, err)
		}
	}
	if v, found, err := pathValue(doc, "list.1"); err != nil || !found || string(v) != "2" {
		t.Errorf("list.1: %s %v %v, want 2", v, found, err)
	}
}

func TestChangedNeedsAFirstReadingWithTheField(t *testing.T) {
	c := Cond{Field: "price", Op: WatchChanged}
	if ok, err := c.holds(json.RawMessage(`{"price": 9}`), json.RawMessage(`{"other": 1}`)); err != nil || ok {
		t.Errorf("changed against a first reading without the field: %v %v, want false", ok, err)
	}
	if ok, err := c.holds(json.RawMessage(`{"price": 9}`), json.RawMessage(`{"price": 10}`)); err != nil || !ok {
		t.Errorf("changed from 10 to 9: %v %v, want true", ok, err)
	}
}

func TestAReadingThatCannotBeCheckedForPlausibilityIsNotBelieved(t *testing.T) {
	w := Watch{
		Field: "price", Op: WatchLT, Value: json.RawMessage(`800`),
		Plausible: []Cond{{Field: "price", Op: WatchGT, Value: json.RawMessage(`"zero"`)}},
	}
	if _, err := w.Holds(json.RawMessage(`{"price": 700}`), nil); err == nil {
		t.Error("a plausibility condition that cannot be evaluated must be an error")
	}
	if !w.SameReading(json.RawMessage(`1.0`), json.RawMessage(`1`)) || w.SameReading(json.RawMessage(`1`), json.RawMessage(`{`)) {
		t.Error("readings are compared by meaning, and JSON that cannot be read is never the same")
	}
}

func TestValidateCondsAndCondsHold(t *testing.T) {
	cap800 := []Cond{{Field: "price", Op: WatchLTE, Value: json.RawMessage(`800`)}}
	if err := ValidateConds(cap800); err != nil {
		t.Fatalf("a cap: %v", err)
	}
	for name, conds := range map[string][]Cond{
		"no field":           {{Op: WatchExists}},
		"changed":            {{Field: "price", Op: WatchChanged}},
		"a value of no kind": {{Field: "price", Op: WatchLT, Value: json.RawMessage(`"x"`)}},
		"too many":           make([]Cond, MaxWatchCount+1),
	} {
		if ValidateConds(conds) == nil {
			t.Errorf("%s: want refused", name)
		}
	}
	if ok, err := CondsHold(cap800, json.RawMessage(`{"price": 790}`)); err != nil || !ok {
		t.Errorf("790 under a cap of 800: %v %v", ok, err)
	}
	if ok, err := CondsHold(cap800, json.RawMessage(`{"price": 810}`)); err != nil || ok {
		t.Errorf("810 under a cap of 800: %v %v", ok, err)
	}
	if ok, err := CondsHold(cap800, json.RawMessage(`[1]`)); err == nil || ok {
		t.Errorf("a document that is no object: %v %v, want an error", ok, err)
	}
}
