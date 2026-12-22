// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestTheScopeOfAHandoffReportIsItsQuestion(t *testing.T) {
	for _, key := range []string{handoffRoot + "wait_ab12", reminderRoot + "wait_ab12/3"} {
		if command, wait, round, known := askScope(key); !known || wait != "wait_ab12" || command != "" || round != 0 {
			t.Errorf("%s: command %q, wait %q, round %d, known %v", key, command, wait, round, known)
		}
	}
	for _, key := range []string{handoffRoot, reminderRoot, reminderRoot + "wait_ab12", reminderRoot + "/3"} {
		if _, _, _, known := askScope(key); known {
			t.Errorf("%q names no question", key)
		}
	}
}

// A reminder that was decided is sent only while its question is open and the person has not put the work aside.
func TestAReminderIsStaleOnceItsQuestionIsGone(t *testing.T) {
	now := time.Now()
	open := func(until time.Time, suspended bool) *runState {
		return &runState{Now: now, Suspended: suspended, InputWait: map[string]string{"close": "wait_ab12"}, InputUntil: map[string]time.Time{"close": until}}
	}
	for name, c := range map[string]struct {
		st   *runState
		key  string
		want bool
	}{
		"open":           {open(now.Add(time.Hour), false), reminderRoot + "wait_ab12/2", false},
		"lapsed":         {open(now, false), reminderRoot + "wait_ab12/2", true},
		"put aside":      {open(now.Add(time.Hour), true), reminderRoot + "wait_ab12/2", true},
		"another":        {open(now.Add(time.Hour), false), reminderRoot + "wait_cd34/2", true},
		"answered":       {&runState{Now: now}, reminderRoot + "wait_ab12/1", true},
		"not a reminder": {&runState{Now: now}, handoffRoot + "wait_ab12", false},
	} {
		if got := staleReminder(c.st, c.key); got != c.want {
			t.Errorf("%s: stale %v, want %v", name, got, c.want)
		}
	}
}

// A step can wait for the person and take another input from an earlier step: the answer is judged without the bound input, which is not
// theirs to give, and nothing else is let off.
func TestAnAnswerIsNotHeldToTheInputsAnEarlierStepGives(t *testing.T) {
	word := map[string]any{"type": "string", "minLength": 1.0}
	for _, c := range []struct{ bound, asked, other string }{{"claim_id", "evidence", "remedy"}, {"version", "name", "note"}} {
		def := taskplanner.CapabilityDef{ID: "x.do", InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{c.bound, c.asked, c.other},
			"properties": map[string]any{c.bound: word, c.asked: word, c.other: word},
		}}
		o := Obligation{Asks: []taskplanner.Ask{{Capability: "x.do", Field: c.asked}}}
		a := ObligationAnswer{Values: map[string]json.RawMessage{c.asked: json.RawMessage(`"given"`)}}
		free := withoutBound(def, map[string]taskplanner.Binding{c.bound: {Step: "first", Output: "id"}})
		if _, err := o.Fill(a, free, json.RawMessage(`{"`+c.other+`":"known"}`)); err != nil {
			t.Errorf("%s: %v", c.bound, err)
		}
		if _, err := o.Fill(a, free, json.RawMessage(`{}`)); !errors.Is(err, ErrAnswerInvalid) {
			t.Errorf("%s: an input that nothing gives was let off: %v", c.other, err)
		}
		if n := len(def.InputSchema["required"].([]any)); n != 3 {
			t.Errorf("the definition in the catalogue was changed: %d required", n)
		}
	}
}
