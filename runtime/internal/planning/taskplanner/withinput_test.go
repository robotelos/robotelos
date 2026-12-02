// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"testing"
)

func twoStepPlan(t *testing.T) Plan {
	t.Helper()
	prop := Proposal{Steps: []ProposedStep{
		{Key: "first", Capability: "x.book", Input: json.RawMessage(`{"party_size":1,"time":"19:00"}`)},
		{Key: "second", Capability: "x.book", Input: json.RawMessage(`{"party_size":2,"time":"20:00"}`)},
	}}
	prop.Goal.Statement = "Book two"
	p, err := Compile(prop, map[string]string{"x.book": "1"})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// An answer changes the input of one step. The plan that results is a plan like any other: it verifies, and its digest says
// that it is not the plan that was adopted.
func TestAnAnswerChangesOneStepAndTheNewPlanVerifies(t *testing.T) {
	old := twoStepPlan(t)
	got, err := old.WithStepInput("first", json.RawMessage(`{"time":"19:00","party_size":4}`))
	if err != nil {
		t.Fatalf("WithStepInput: %v", err)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("the new plan does not verify: %v", err)
	}
	if got.Digest == old.Digest {
		t.Fatal("a plan with another input has the digest of the old one")
	}
	if string(got.Steps[0].Input) != `{"party_size":4,"time":"19:00"}` {
		t.Errorf("the input of the step is %s", got.Steps[0].Input)
	}
	if string(got.Steps[1].Input) != string(old.Steps[1].Input) {
		t.Errorf("another step changed: %s", got.Steps[1].Input)
	}
}

func TestTheOldPlanIsLeftAsItWas(t *testing.T) {
	old := twoStepPlan(t)
	before := string(old.Steps[0].Input)
	if _, err := old.WithStepInput("first", json.RawMessage(`{"party_size":9,"time":"19:00"}`)); err != nil {
		t.Fatal(err)
	}
	if string(old.Steps[0].Input) != before {
		t.Errorf("the adopted plan was changed in place: %s", old.Steps[0].Input)
	}
	if err := old.Verify(); err != nil {
		t.Errorf("the adopted plan no longer verifies: %v", err)
	}
}

func TestAStepThatIsNotInThePlanCannotBeFilled(t *testing.T) {
	if _, err := twoStepPlan(t).WithStepInput("third", json.RawMessage(`{}`)); !errors.Is(err, ErrNoSuchStep) {
		t.Fatalf("WithStepInput = %v, want ErrNoSuchStep", err)
	}
}

// A step that waits for values of the person says which, in the plan itself: the tree reads it from there, so that what may not be sent
// is decided by the plan and not by something beside it.
func TestAStepCanSayWhichOfItsValuesAreStillOpen(t *testing.T) {
	old := twoStepPlan(t)
	got, err := old.WithOpen("first", []string{"time", "party_size", "time"})
	if err != nil {
		t.Fatalf("WithOpen: %v", err)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("the plan with open values does not verify: %v", err)
	}
	if want := []string{"party_size", "time"}; len(got.Steps[0].Open) != 2 || got.Steps[0].Open[0] != want[0] || got.Steps[0].Open[1] != want[1] {
		t.Errorf("the open values are %v, want %v: sorted, each once", got.Steps[0].Open, want)
	}
	if got.Digest == old.Digest {
		t.Error("a plan whose step waits has the digest of one whose step does not")
	}
	if len(got.Steps[1].Open) != 0 || len(old.Steps[0].Open) != 0 {
		t.Error("another step, or the adopted plan, was changed")
	}
}

func TestAStepThatIsNotInThePlanCannotWait(t *testing.T) {
	if _, err := twoStepPlan(t).WithOpen("third", []string{"x"}); !errors.Is(err, ErrNoSuchStep) {
		t.Fatalf("WithOpen = %v, want ErrNoSuchStep", err)
	}
}

// The answer fills every value the step waited for, so the new plan has nothing open.
func TestFillingAStepClearsWhatWasOpen(t *testing.T) {
	waiting, err := twoStepPlan(t).WithOpen("first", []string{"party_size"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := waiting.WithStepInput("first", json.RawMessage(`{"time":"19:00","party_size":4}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps[0].Open) != 0 {
		t.Fatalf("the step still waits after it was filled: %v", got.Steps[0].Open)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("the filled plan does not verify: %v", err)
	}
}

func TestNoOpenValuesAreTheSameAsNone(t *testing.T) {
	a, _ := twoStepPlan(t).WithOpen("first", nil)
	if a.Digest != twoStepPlan(t).Digest || a.Steps[0].Open != nil {
		t.Errorf("nothing open must change nothing: %v", a.Steps[0].Open)
	}
}

func TestTheSameFilledInputGivesTheSameDigest(t *testing.T) {
	a, err1 := twoStepPlan(t).WithStepInput("first", json.RawMessage(`{"party_size":4,"time":"19:00"}`))
	b, err2 := twoStepPlan(t).WithStepInput("first", json.RawMessage(`{"time":"19:00","party_size":4}`))
	if err1 != nil || err2 != nil || a.Digest != b.Digest {
		t.Fatalf("the order of the keys must not matter: %v %v %s %s", err1, err2, a.Digest, b.Digest)
	}
}

// A change of a value that is not open, in a step that still waits for others, leaves what it waits for as it was: the step is not
// answered by it.
func TestChangingAValueOfAWaitingStepKeepsWhatItWaitsFor(t *testing.T) {
	waiting, err := twoStepPlan(t).WithOpen("first", []string{"party_size"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := waiting.WithStepChange("first", json.RawMessage(`{"time":"20:15","party_size":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps[0].Open) != 1 || got.Steps[0].Open[0] != "party_size" {
		t.Errorf("the step still waits for %v, want party_size", got.Steps[0].Open)
	}
	if string(got.Steps[0].Input) != `{"party_size":1,"time":"20:15"}` {
		t.Errorf("the input is %s", got.Steps[0].Input)
	}
	if err := got.Verify(); err != nil {
		t.Errorf("the changed plan does not verify: %v", err)
	}
	if _, err := waiting.WithStepChange("third", json.RawMessage(`{}`)); !errors.Is(err, ErrNoSuchStep) {
		t.Errorf("a step that is not in the plan: %v", err)
	}
}
