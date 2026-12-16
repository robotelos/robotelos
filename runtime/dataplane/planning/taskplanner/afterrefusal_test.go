// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"errors"
	"testing"
)

// The mark that a step may still run after an earlier step was refused (robotelos/robotelos#49) is the runtime's: the new plan is a
// revision with its own digest, and it verifies when loaded.
func TestWithStepAfterRefusalMarksOneStepAndTheNewPlanVerifies(t *testing.T) {
	old := twoStepPlan(t)
	got, err := old.WithStepAfterRefusal("second")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Steps[1].AfterRefusal || got.Steps[0].AfterRefusal {
		t.Fatalf("only the named step is marked: %+v", got.Steps)
	}
	if old.Steps[1].AfterRefusal {
		t.Error("the adopted plan was changed in place")
	}
	if got.Digest == old.Digest {
		t.Error("the digest did not change with the mark")
	}
	if err := got.Verify(); err != nil {
		t.Errorf("the marked plan does not verify: %v", err)
	}
	if _, err := old.WithStepAfterRefusal("nope"); !errors.Is(err, ErrNoSuchStep) {
		t.Errorf("an unknown step: %v", err)
	}
}

// A model answer cannot set the mark: the proposal is decoded strictly and has no such field, and Admit never sets it.
func TestAModelCannotMarkAStepToRunAfterARefusal(t *testing.T) {
	raw := `{"goal":{"statement":"x"},"steps":[{"key":"a","capability":"x.book","input":{},"afterRefusal":true}]}`
	if _, err := Decode([]byte(raw)); err == nil {
		t.Fatal("a proposal with afterRefusal was accepted")
	}
	for _, s := range twoStepPlan(t).Steps {
		if s.AfterRefusal {
			t.Errorf("compile marked step %s", s.Key)
		}
	}
}
