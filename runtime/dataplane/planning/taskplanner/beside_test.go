// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"slices"
	"testing"
)

// A plan that the person changed is marked where a new step would make a second thing beside one that stays (robotelos/robotelos#1010).
func TestAStepThatMakesASecondThingBesideAKeptOneWaitsForAYes(t *testing.T) {
	cat := endingCatalog(t)
	step := func(key, capability string) Step { return Step{Key: key, Capability: capability} }
	find := func(p Plan, key string) Step {
		i := slices.IndexFunc(p.Steps, func(s Step) bool { return s.Key == key })
		return p.Steps[i]
	}
	for _, tc := range []struct {
		name   string
		steps  []Step
		kept   []string
		sent   []string
		beside []string // of the step "new"
	}{
		{"the same capability again", []Step{step("first", "table.book"), step("new", "table.book")}, []string{"first"}, nil, []string{"first"}},
		{"another capability of the same type", []Step{step("first", "table.book"), step("new", "bistro.seat")}, []string{"first"}, nil, []string{"first"}},
		{"a thing of another type", []Step{step("first", "table.book"), step("new", "machine.rent")}, []string{"first"}, nil, nil},
		{"nothing took effect", []Step{step("first", "table.book"), step("new", "table.book")}, nil, nil, nil},
		{"the plan ends the kept one", []Step{step("first", "table.book"), step("end", "table.cancel"), step("new", "table.book")}, []string{"first"}, nil, nil},
		{"a step that was sent and did nothing", []Step{step("first", "table.book"), step("new", "table.book")}, []string{"first"}, []string{"first", "new"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := Plan{Steps: tc.steps, Digest: "sha256:before"}
			got, err := before.WithBeside(cat, tc.kept, tc.sent)
			if err != nil {
				t.Fatal(err)
			}
			s := find(got, "new")
			if !slices.Equal(s.Beside, tc.beside) {
				t.Fatalf("beside %v, want %v", s.Beside, tc.beside)
			}
			if marked := len(tc.beside) > 0; s.Confirm != marked || (got.Digest != before.Digest) != marked {
				t.Errorf("confirm %v, digest changed %v, want both %v", s.Confirm, got.Digest != before.Digest, marked)
			}
			if first := find(got, "first"); len(first.Beside) != 0 || first.Confirm {
				t.Errorf("the step that took effect is asked about: %+v", first)
			}
			if len(before.Steps[len(before.Steps)-1].Beside) != 0 {
				t.Error("the plan it was made from was changed")
			}
		})
	}
}

// What only tells the person something is not asked about: a second reminder beside one that stays.
func TestASecondNoticeBesideAKeptOneIsNotAskedAbout(t *testing.T) {
	notice := madeDef("note.make", "note", "note_id")
	notice.Approval = AskNever
	cat, err := NewRegistry(notice)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Plan{Steps: []Step{{Key: "first", Capability: "note.make"}, {Key: "new", Capability: "note.make"}}}.WithBeside(cat, []string{"first"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Steps[1].Confirm || len(got.Steps[1].Beside) != 0 {
		t.Errorf("a second notice waits for a yes: %+v", got.Steps[1])
	}
}

// A step that needs the person's approval anyway keeps it and gets no second question.
func TestAStepWithApprovalIsNotConfirmedASecondTime(t *testing.T) {
	cat := endingCatalog(t)
	got, err := Plan{Steps: []Step{{Key: "first", Capability: "table.book"}, {Key: "new", Capability: "table.book", Approval: true}}}.WithBeside(cat, []string{"first"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := got.Steps[1]; s.Confirm || !slices.Equal(s.Beside, []string{"first"}) {
		t.Errorf("the step is %+v: it keeps its approval, and the question still says what stays", s)
	}
}
