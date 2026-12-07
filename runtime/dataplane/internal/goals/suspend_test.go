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

// The rules are those of suspendGoal and resumeGoal in the predecessor (packages/domain/src/goal/aggregate.ts): only an active goal is
// suspended, only a suspended goal is resumed, and nothing but the status and the revision changes. The reason is kept in the event.
func TestAnActiveGoalCanBeSuspendedAndResumedWithItsDefinitionUntouched(t *testing.T) {
	g := activeGoal(t)
	now := t0.Add(time.Minute)
	paused, evs, err := g.Suspend("  wait   until   Friday ", now)
	if err != nil {
		t.Fatal(err)
	}
	if paused.Status != Suspended || paused.Revision != g.Revision+1 || paused.DefinitionRevision != g.DefinitionRevision || !paused.UpdatedAt.Equal(now) {
		t.Errorf("only the status and the revision change: %+v", paused)
	}
	if len(evs) != 1 || evs[0].Type != EventSuspended {
		t.Fatalf("%+v", evs)
	}
	var data struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(evs[0].Data, &data); err != nil || data.Reason != "wait until Friday" {
		t.Errorf("the reason is normalized: %q %v", data.Reason, err)
	}
	if g.Status != Active {
		t.Error("the aggregate is a value: the original is unchanged")
	}

	back, evs, err := paused.Resume("", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if back.Status != Active || back.Revision != paused.Revision+1 || back.Objective != g.Objective || len(back.Criteria) != len(g.Criteria) {
		t.Errorf("resumed goal is the same goal, active again: %+v", back)
	}
	if len(evs) != 1 || evs[0].Type != EventResumed {
		t.Fatalf("%+v", evs)
	}
}

func TestOnlyAnActiveGoalIsSuspendedAndOnlyASuspendedGoalIsResumed(t *testing.T) {
	active := activeGoal(t)
	proposed, _, _ := Propose(ProposeInput{ID: "g2", AccountID: "a", ConversationID: "c", Objective: "x", Criteria: reserved(), Now: t0})
	abandoned, _, _ := active.Abandon("x", t0)
	achieved, _, _ := active.Achieve(Evaluate(reserved(), map[string]json.RawMessage{"reservation.status": json.RawMessage(`"confirmed"`)}), t0)
	suspended, _, _ := active.Suspend("x", t0)
	blocked := active
	blocked.Status = Blocked

	for name, g := range map[string]Goal{"proposed": proposed, "abandoned": abandoned, "achieved": achieved, "blocked": blocked, "suspended twice": suspended} {
		if _, _, err := g.Suspend("x", t0); !errors.Is(err, ErrWrongStatus) {
			t.Errorf("suspend a %s goal: %v", name, err)
		}
	}
	for name, g := range map[string]Goal{"active": active, "proposed": proposed, "abandoned": abandoned, "achieved": achieved, "blocked": blocked} {
		if _, _, err := g.Resume("x", t0); !errors.Is(err, ErrWrongStatus) {
			t.Errorf("resume a %s goal: %v", name, err)
		}
	}
}

// A goal that is paused can still be dropped: the person changes their mind while it waits.
func TestASuspendedGoalCanBeAbandoned(t *testing.T) {
	suspended, _, _ := activeGoal(t).Suspend("x", t0)
	if got, _, err := suspended.Abandon("never mind", t0); err != nil || got.Status != Abandoned {
		t.Errorf("%+v %v", got, err)
	}
}

// A paused goal is not finished by evidence, and its plan is not rewritten, until it is resumed.
func TestASuspendedGoalIsNeitherAchievedNorRevised(t *testing.T) {
	suspended, _, _ := activeGoal(t).Suspend("x", t0)
	ev := Evaluate(reserved(), map[string]json.RawMessage{"reservation.status": json.RawMessage(`"confirmed"`)})
	if _, _, err := suspended.Achieve(ev, t0); !errors.Is(err, ErrWrongStatus) {
		t.Errorf("achieve: %v", err)
	}
	if _, _, err := suspended.ReviseCriteria(reserved(), t0); !errors.Is(err, ErrWrongStatus) {
		t.Errorf("revise: %v", err)
	}
}

func TestTheReasonOfASuspensionIsBounded(t *testing.T) {
	if _, _, err := activeGoal(t).Suspend(strings.Repeat("x", maxReason+1), t0); !errors.Is(err, ErrInvalid) {
		t.Errorf("too long a reason: %v", err)
	}
	if _, _, err := activeGoal(t).Suspend(strings.Repeat("x", maxReason), t0); err != nil {
		t.Errorf("the longest reason: %v", err)
	}
}
