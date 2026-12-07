// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"errors"
	"testing"
	"time"
)

// A plan that is revised changes how the goal is shown to be reached, not what the person wants:
// the Goal is the same, with the same definition, and its journal says the criteria were revised.
func TestTheCriteriaOfAGoalCanBeRevisedWithoutChangingWhatIsWanted(t *testing.T) {
	g := activeGoal(t)
	revised, evs, err := g.ReviseCriteria([]Criterion{{Key: "walk", Fact: "walk.route", Op: OpExists}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if revised.ID != g.ID || revised.Objective != g.Objective || revised.DefinitionRevision != g.DefinitionRevision || revised.Status != Active {
		t.Errorf("the goal is the same goal: %+v", revised)
	}
	if revised.Revision != g.Revision+1 || len(evs) != 1 || evs[0].Type != EventCriteriaRevised {
		t.Errorf("the journal says what happened: %d %+v", revised.Revision, evs)
	}
	if len(revised.Criteria) != 1 || revised.Criteria[0].Key != "walk" {
		t.Errorf("the criteria are the new ones: %+v", revised.Criteria)
	}
}

func TestOnlyAnActiveGoalWithValidCriteriaCanHaveThemRevised(t *testing.T) {
	g := activeGoal(t)
	if _, _, err := g.ReviseCriteria(nil, time.Now()); !errors.Is(err, ErrInvalid) {
		t.Errorf("a goal needs criteria: %v", err)
	}
	dup := []Criterion{{Key: "a", Fact: "a.x", Op: OpExists}, {Key: "a", Fact: "a.y", Op: OpExists}}
	if _, _, err := g.ReviseCriteria(dup, time.Now()); !errors.Is(err, ErrInvalid) {
		t.Errorf("a key twice: %v", err)
	}
	done, _, _ := g.Abandon("never mind", time.Now())
	if _, _, err := done.ReviseCriteria([]Criterion{{Key: "a", Fact: "a.x", Op: OpExists}}, time.Now()); !errors.Is(err, ErrWrongStatus) {
		t.Errorf("a goal that is over cannot be revised: %v", err)
	}
}
