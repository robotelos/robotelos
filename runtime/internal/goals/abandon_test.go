// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func activeGoal(t *testing.T) Goal {
	t.Helper()
	g, _, err := Propose(ProposeInput{ID: "g1", AccountID: "a", ConversationID: "c", Objective: "Reserve a table", Criteria: reserved(), Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	g, _, err = g.Activate(t0)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// The idea is from abandon-goal-command.ts of the predecessor: abandoning ends the pursuit and
// nothing else. What has been done stays done, and the aggregate does not touch it.
func TestAnActiveGoalCanBeAbandonedAndTheReasonIsKept(t *testing.T) {
	g := activeGoal(t)
	now := t0.Add(time.Minute)
	got, evs, err := g.Abandon("  never   mind  ", now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != Abandoned || got.Revision != g.Revision+1 || got.DefinitionRevision != g.DefinitionRevision || !got.UpdatedAt.Equal(now) {
		t.Errorf("only the status and the revision change, not the definition: %+v", got)
	}
	if len(evs) != 1 || evs[0].Type != EventAbandoned {
		t.Fatalf("%+v", evs)
	}
	var data struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(evs[0].Data, &data); err != nil || data.Reason != "never mind" {
		t.Errorf("the reason is normalized like the TypeScript command does: %q %v", data.Reason, err)
	}
	if g.Status != Active {
		t.Error("the aggregate is a value: the original is unchanged")
	}
}

func TestAProposedGoalCanBeAbandonedToo(t *testing.T) {
	g, _, _ := Propose(ProposeInput{ID: "g1", AccountID: "a", ConversationID: "c", Objective: "x", Criteria: reserved(), Now: t0})
	if got, _, err := g.Abandon("", t0); err != nil || got.Status != Abandoned {
		t.Errorf("%+v %v", got, err)
	}
}

// A finished goal is not reopened (D11 of the TypeScript decisions), and abandoning twice is a
// wrong status, which the caller turns into "already done" or "already stopped".
func TestAGoalThatIsFinishedCannotBeAbandoned(t *testing.T) {
	g := activeGoal(t)
	achieved, _, err := g.Achieve(Evaluate(reserved(), map[string]json.RawMessage{"reservation.status": json.RawMessage(`"confirmed"`)}), t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := achieved.Abandon("x", t0); !errors.Is(err, ErrWrongStatus) {
		t.Errorf("an achieved goal: %v", err)
	}
	once, _, _ := g.Abandon("x", t0)
	if _, _, err := once.Abandon("x", t0); !errors.Is(err, ErrWrongStatus) {
		t.Errorf("abandoned twice: %v", err)
	}
}

func TestTheReasonIsBounded(t *testing.T) {
	if _, _, err := activeGoal(t).Abandon(strings.Repeat("x", 501), t0); !errors.Is(err, ErrInvalid) {
		t.Errorf("a reason of more than 500 characters is refused: %v", err)
	}
}
