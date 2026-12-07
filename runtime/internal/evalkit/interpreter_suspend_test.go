// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// A turn that asks the work to wait, or to go on, is labelled as one, and the model is told what is going on and what waits.
func TestAWishToWaitOrToGoOnIsALabelAndTheModelIsToldWhatIsOpen(t *testing.T) {
	m := &seeing{answers: map[string]string{
		"wait with that": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SUSPEND_WORK"}]}`,
		"go on":          `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"RESUME_WORK"}]}`,
	}}
	cs := []evalkit.Case{
		{ID: "wait", Say: "wait with that", Want: evalkit.Suspend, OpenWork: []string{"Book a table"}},
		{ID: "go", Say: "go on", Want: evalkit.Resume, OpenPaused: []string{"Book a table"}},
	}
	r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{K: 1})
	if r.Metrics.Exact != 2 {
		t.Errorf("both turns are labelled right: %+v", r.Metrics)
	}
	if len(m.seen) != 2 || len(m.seen[0].OpenWork) != 1 || len(m.seen[0].OpenPaused) != 0 || len(m.seen[1].OpenPaused) != 1 || len(m.seen[1].OpenWork) != 0 {
		t.Errorf("the model is told what is going on and what waits: %+v", m.seen)
	}
}

func TestADatasetMayLabelATurnAsAWishToWaitOrToGoOn(t *testing.T) {
	raw := `{"version":1,"cases":[{"id":"a","say":"hold on","want":"suspend","openWork":["Book a table"]},{"id":"b","say":"go on","want":"resume","openPaused":["Book a table"]}]}`
	cs, err := evalkit.DecodeCases([]byte(raw))
	if err != nil || len(cs) != 2 || len(cs[1].OpenPaused) != 1 {
		t.Fatalf("%+v %v", cs, err)
	}
}

// A case can carry what the interpreter is told in the real conversation while a question about values is open: the fields that are asked, and
// the values that may be changed. Found live: a correction ("four, no wait, five") was read as four only when the known values were shown, and
// no case could show them.
func TestACaseCanCarryTheOpenValuesAndTheKnownValues(t *testing.T) {
	m := &seeing{answers: map[string]string{
		"four, no wait, five": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"party_size","value":"5"}]}]}`,
	}}
	cs := []evalkit.Case{{
		ID: "c", Say: "four, no wait, five", Want: evalkit.Answer,
		OpenFields:  []interaction.OpenField{{Field: "party_size", Description: "How many people"}},
		KnownFields: []interaction.KnownField{{Field: "book_table.time", Description: "the time", Now: "19:00"}},
	}}
	r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{K: 1})
	if r.Metrics.Exact != 1 || len(m.seen) != 1 || len(m.seen[0].OpenFields) != 1 || len(m.seen[0].KnownFields) != 1 {
		t.Errorf("%+v %+v", r.Metrics, m.seen)
	}
}

// A case can say which values the person gave: an answer with the right act and the wrong number is wrong (the live failure: "four, no wait,
// five" was read as 4).
func TestACaseCanSayWhichValuesThePersonGave(t *testing.T) {
	m := &seeing{answers: map[string]string{
		"four, no wait, five": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"party_size","value":"4"}]}]}`,
		"five":                `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"party_size","value":"5"}]}]}`,
	}}
	open := []interaction.OpenField{{Field: "party_size", Description: "How many people"}}
	cs := []evalkit.Case{
		{ID: "wrong", Say: "four, no wait, five", Want: evalkit.Answer, OpenFields: open, WantValues: map[string]string{"party_size": "5"}},
		{ID: "right", Say: "five", Want: evalkit.Answer, OpenFields: open, WantValues: map[string]string{"party_size": "5"}},
	}
	r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{K: 1})
	if r.Metrics.Exact != 1 {
		t.Errorf("only the right value counts: %+v", r.Metrics)
	}
}
