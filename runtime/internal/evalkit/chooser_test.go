// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

type choosing struct{ answers map[string]string }

func (c choosing) Choose(_ context.Context, r interaction.ChooseRequest) (json.RawMessage, error) {
	return json.RawMessage(`{"ref":"` + c.answers[r.TurnText] + `"}`), nil
}

var works = []interaction.Candidate{{Ref: "g1", Objective: "a taxi", Status: "ACTIVE"}, {Ref: "g2", Objective: "a hotel", Status: "ACTIVE"}}

// The chooser is measured like the interpreter: what it picked against what it should, and which mistakes are worse. Acting on the wrong
// piece of work is the worst; asking when the person was clear is the mildest; guessing when the person was not clear sits between.
func TestTheChooserIsMeasuredByWhatItPickedAndWhichMistakeItMade(t *testing.T) {
	m := choosing{answers: map[string]string{"right": "g1", "wrong": "g2", "missed": "none", "guess": "g1", "clear none": "none"}}
	cases := []evalkit.ChooseCase{
		{ID: "a", Say: "right", Act: interaction.ActCancelWork, Works: works, Want: "g1"},
		{ID: "b", Say: "wrong", Act: interaction.ActCancelWork, Works: works, Want: "g1"},
		{ID: "c", Say: "missed", Act: interaction.ActCancelWork, Works: works, Want: "g1"},
		{ID: "d", Say: "guess", Act: interaction.ActCancelWork, Works: works, Want: "none"},
		{ID: "e", Say: "clear none", Act: interaction.ActCancelWork, Works: works, Want: "none"},
	}
	r := evalkit.RunChooser(context.Background(), m, cases, evalkit.Options{K: 2})
	got := r.Metrics
	if got.Runs != 10 || got.Exact != 4 || got.WrongWork != 2 || got.Asked != 2 || got.Guessed != 2 {
		t.Errorf("%+v", got)
	}
}

func TestADatasetOfChoicesIsReadStrictly(t *testing.T) {
	raw := `{"version":1,"cases":[{"id":"a","say":"forget the hotel","act":"CANCEL_WORK","works":[{"Ref":"g1","Objective":"a taxi","Status":"ACTIVE"},{"Ref":"g2","Objective":"a hotel","Status":"ACTIVE"}],"want":"g2","set":"dev"}]}`
	cs, err := evalkit.DecodeChooseCases([]byte(raw))
	if err != nil || len(cs) != 1 || cs[0].Want != "g2" {
		t.Fatalf("%+v %v", cs, err)
	}
	for name, bad := range map[string]string{
		"a want that is no ref": `{"version":1,"cases":[{"id":"a","say":"x","act":"CANCEL_WORK","works":[{"Ref":"g1","Objective":"a","Status":"ACTIVE"},{"Ref":"g2","Objective":"b","Status":"ACTIVE"}],"want":"g9","set":"dev"}]}`,
		"one work only":         `{"version":1,"cases":[{"id":"a","say":"x","act":"CANCEL_WORK","works":[{"Ref":"g1","Objective":"a","Status":"ACTIVE"}],"want":"g1","set":"dev"}]}`,
		"an unknown field":      `{"version":1,"cases":[{"id":"a","say":"x","act":"CANCEL_WORK","works":[],"want":"none","oops":1}]}`,
	} {
		if _, err := evalkit.DecodeChooseCases([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// The dataset that is measured is itself valid: every want is a ref of its works.
func TestTheShippedDatasetOfChoicesIsValid(t *testing.T) {
	raw, err := os.ReadFile("testdata/chooser.json")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := evalkit.DecodeChooseCases(raw)
	if err != nil || len(cs) < 30 {
		t.Fatalf("%d cases, %v", len(cs), err)
	}
	var dev, held int
	for _, c := range cs {
		switch c.Set {
		case "dev":
			dev++
		case "held":
			held++
		}
	}
	if dev == 0 || held == 0 {
		t.Errorf("dev %d, held %d", dev, held)
	}
}
