// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func achievedGoal(t *testing.T) Goal {
	t.Helper()
	g, _, err := Propose(ProposeInput{ID: "g1", AccountID: "a", ConversationID: "c", Objective: "Reserve a table", Criteria: reserved(), Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = g.Activate(t0); err != nil {
		t.Fatal(err)
	}
	if g, _, err = g.Achieve(Evaluate(g.Criteria, map[string]json.RawMessage{"reservation.status": json.RawMessage(`"confirmed"`)}), t0); err != nil {
		t.Fatal(err)
	}
	return g
}

// ADR 0052 decision 4: an effect of an achieved goal that the world undid is recorded on it, and the goal stays ACHIEVED.
func TestAnUndoneEffectIsRecordedAndTheGoalStaysAchieved(t *testing.T) {
	g := achievedGoal(t)
	undone, ev, err := g.Undo("booking/R-1", t0)
	if err != nil {
		t.Fatal(err)
	}
	if undone.Status != Achieved || undone.Revision != g.Revision+1 || undone.DefinitionRevision != g.DefinitionRevision {
		t.Errorf("after the undo: %+v", undone)
	}
	if len(ev) != 1 || ev[0].Type != EventUndone || !strings.Contains(string(ev[0].Data), `"effect":"booking/R-1"`) {
		t.Errorf("events %+v", ev)
	}
	if _, _, err := g.Undo(" ", t0); !errors.Is(err, ErrInvalid) {
		t.Errorf("an undo without its key: %v", err)
	}
	for _, s := range []Status{Proposed, Active, Abandoned, Suspended} {
		g.Status = s
		if _, _, err := g.Undo("booking/R-1", t0); !errors.Is(err, ErrWrongStatus) {
			t.Errorf("a %s goal: %v", s, err)
		}
	}
}

// A successor names the goal it follows, in its state and in its first event; a goal a person asked for names none.
func TestASuccessorNamesTheGoalItFollows(t *testing.T) {
	g, ev, err := Propose(ProposeInput{ID: "g2", AccountID: "a", ConversationID: "c", Objective: "Reserve a table", Criteria: reserved(), Follows: "g1", Now: t0})
	if err != nil || g.Follows != "g1" || !strings.Contains(string(ev[0].Data), `"follows":"g1"`) {
		t.Fatalf("%+v %s %v", g, ev[0].Data, err)
	}
	_, ev, _ = Propose(ProposeInput{ID: "g3", AccountID: "a", ConversationID: "c", Objective: "Reserve a table", Criteria: reserved(), Now: t0})
	if strings.Contains(string(ev[0].Data), "follows") {
		t.Errorf("a goal a person asked for names one it follows: %s", ev[0].Data)
	}
}

// A goal that is still worked on records what it lost and keeps its status (robotelos/robotelos#1006).
func TestALossIsRecordedWhileAGoalIsStillWorkedOn(t *testing.T) {
	g := achievedGoal(t)
	for _, s := range []Status{Proposed, Active, Blocked, Suspended} {
		g.Status = s
		lost, ev, err := g.Lose("booking/R-1", t0)
		if err != nil {
			t.Fatalf("a %s goal: %v", s, err)
		}
		if lost.Status != s || lost.Revision != g.Revision+1 || len(ev) != 1 || ev[0].Type != EventUndone {
			t.Errorf("a %s goal after the loss: %+v %+v", s, lost, ev)
		}
	}
	g.Status = Active
	if _, _, err := g.Lose(" ", t0); !errors.Is(err, ErrInvalid) {
		t.Errorf("a loss without its key: %v", err)
	}
	for _, s := range []Status{Achieved, Abandoned} {
		g.Status = s
		if _, _, err := g.Lose("booking/R-1", t0); !errors.Is(err, ErrWrongStatus) {
			t.Errorf("a %s goal: %v", s, err)
		}
	}
}
