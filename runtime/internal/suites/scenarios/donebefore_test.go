//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A wish said again in the same conversation (robotelos/robotelos#56): the question for the yes says that it was done before, a yes does
// it once more whatever step key the planner wrote, and a no leaves the one that is there.

const bookTableAgain = "I would like a table for two at 19:00, please"

// withStepKey is ReserveAnswer with another step key: the same capability and the same input.
func withStepKey(t *testing.T, key string) string {
	t.Helper()
	out := strings.Replace(ReserveAnswer, `"key":"reserve"`, `"key":"`+key+`"`, 1)
	if out == ReserveAnswer {
		t.Fatal("ReserveAnswer has no step key reserve")
	}
	return out
}

// repeatWorld is a conversation on the product's catalog, where a table waits for a yes, with the plans of its turns.
func repeatWorld(t *testing.T, plans ...string) *world {
	t.Helper()
	w := plannerWorld(t, plans[0])
	w.appendAnswers(plans[1:]...)
	w.catalog = capabilities.Registry()
	w.interp.On(bookTableAgain, InterpretWork)
	return w
}

// asked says text, waits for the question and reports whether it said that the same was done before.
func (c *talk) asked(text string) bool {
	c.w.t.Helper()
	c.say(text, "yes or no")
	c.w.eventually("the question to be open", func() bool { return c.w.openApprovals() == 1 })
	before, _ := c.w.approvalFacts()[narrator.DataDoneBefore].(bool)
	return before
}

// answered gives the n-th decision and waits until that many runs have ended.
func (w *world) answered(decision string, n int) {
	w.t.Helper()
	if err := w.decide(decision, fmt.Sprintf("evt_decision_%d", n)); err != nil {
		w.t.Fatal(err)
	}
	w.eventually(fmt.Sprintf("%d runs to end", n), func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status IN ('COMPLETED', 'CANCELLED')`) == n
	})
}

func TestDB1_AYesToTheSameWishAgainBooksOnceMore(t *testing.T) {
	for name, key := range map[string]string{"the same step key": "reserve", "another step key": "reserve_table"} {
		t.Run(name, func(t *testing.T) {
			again := ReserveAnswer
			if key != "reserve" {
				again = withStepKey(t, key)
			}
			w := repeatWorld(t, ReserveAnswer, again)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			if c.asked("Book a table for two at 19:00") {
				t.Error("the first question says that it was done before")
			}
			w.answered("APPROVE", 1)
			for n := 2; n <= 3; n++ {
				if !c.asked(bookTableAgain) {
					t.Errorf("question %d does not say that it was done before", n)
				}
				w.answered("APPROVE", n)
				if made, calls := w.rest.Counts(); made != n || calls != n {
					t.Fatalf("%d tables in %d calls after %d yeses", made, calls, n)
				}
			}
		})
	}
}

func TestDB2_ANoToTheSameWishAgainLeavesTheOneThatIsThere(t *testing.T) {
	w := repeatWorld(t, ReserveAnswer, withStepKey(t, "reserve_table"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.asked("Book a table for two at 19:00")
	w.answered("APPROVE", 1)
	if !c.asked(bookTableAgain) {
		t.Error("the question does not say that it was done before")
	}
	w.answered("REJECT", 2)
	if made, calls := w.rest.Counts(); made != 1 || calls != 1 {
		t.Errorf("%d tables in %d calls after a no, want the first only", made, calls)
	}
}

// What was not done, or was something else, is not said to be done: another input, a first question that was answered no, and the same wish
// in another conversation.
func TestDB3_OnlyTheSameThingThatWasDoneHereCounts(t *testing.T) {
	three := strings.Replace(ReserveAnswer, `"party_size":2`, `"party_size":3`, 1)
	if three == ReserveAnswer {
		t.Fatal("the control needs another input")
	}
	for name, tc := range map[string]struct {
		second, first string
		elsewhere     bool
	}{
		"another input":        {second: three, first: "APPROVE"},
		"a no the first time":  {second: ReserveAnswer, first: "REJECT"},
		"another conversation": {second: ReserveAnswer, first: "APPROVE", elsewhere: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := repeatWorld(t, ReserveAnswer, tc.second)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.asked("Book a table for two at 19:00")
			w.answered(tc.first, 1)
			if tc.elsewhere {
				c = w.converse()
			}
			if c.asked(bookTableAgain) {
				t.Error("the question says that it was done before")
			}
		})
	}
}

// A table that was cancelled since is no table the person has: booking it again is a first booking.
func TestDB4_WhatWasCancelledSinceWasNotDoneBefore(t *testing.T) {
	w, stub := supersedeWorld(t, realCancel(t), true)
	cat := RestaurantCatalog()
	def := cat[capabilities.RestaurantReserve]
	def.Approval = taskplanner.AskAlways
	cat[capabilities.RestaurantReserve] = def
	w.catalog = cat
	w.appendAnswers(cancelProposal(`{"reservation_id": "R-invented"}`), ReserveProposal, ReserveProposal)
	w.interp.On(bookTableAgain, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.asked("Book a table for two at 19:00")
	w.answered("APPROVE", 1)
	c.asked(cancelTable)
	w.answered("APPROVE", 2)
	if c.asked(bookAgain) {
		t.Error("the question says that the cancelled table was booked before")
	}
	w.answered("APPROVE", 3)
	if !c.asked(bookTableAgain) {
		t.Error("the question does not say that the table was booked again since the cancel")
	}
	w.answered("APPROVE", 4)
	if n := len(effectsOf(stub, capabilities.RestaurantReserve)); n != 3 {
		t.Errorf("%d tables, want the first, the one after the cancel and one more", n)
	}
}

// A process that ends after the provider took the second booking does not make a third: the retry has the key of that yes.
func TestDB5_ARetryOfTheSecondBookingIsTheSameBooking(t *testing.T) {
	w := repeatWorld(t, ReserveAnswer, ReserveAnswer)
	var once sync.Once
	sent := 0
	crashed := w.start(w.engine("engine-a", engine.Hooks{AfterDispatch: func(key string) error {
		if !strings.HasPrefix(key, "c/") {
			return nil
		}
		sent++
		if sent < 2 {
			return nil
		}
		var err error
		once.Do(func() { err = engine.ErrCrash })
		return err
	}}))
	c := w.converse()
	c.asked("Book a table for two at 19:00")
	w.answered("APPROVE", 1)
	c.asked(bookTableAgain)
	if err := w.decide("APPROVE", "evt_decision_2"); err != nil && !errors.Is(err, engine.ErrNothingToApprove) {
		t.Fatal(err)
	}
	w.crashed(crashed)
	w.start(w.engine("engine-b", engine.Hooks{}))
	w.eventually("the second run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 2
	})
	if made, _ := w.rest.Counts(); made != 2 {
		t.Errorf("%d tables after a retry of the second, want 2", made)
	}
}

// Another person of the conversation who wants the same gets one of their own, not the booking of the first; they are not told of it.
func TestDB6_AnotherPersonGetsTheirOwnBookingAndIsNotToldOfTheFirst(t *testing.T) {
	w := repeatWorld(t, ReserveAnswer, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	group, err := w.client.StartGroup(w.ctx, "Dinner", "concierge")
	if err != nil {
		t.Fatal(err)
	}
	c := &talk{w: w, conv: group}
	c.sayTo(groupAgent(t, c), "Book a table for two at 19:00", "yes or no")
	w.eventually("the first question to be open", func() bool { return w.openApprovals() == 1 })
	w.answered("APPROVE", 1)
	if err := group.Invite(w.ctx, bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	joined, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, group.ID())
	if err != nil {
		t.Fatal(err)
	}
	his := &talk{w: w, conv: joined}
	if err := joined.Send(w.ctx, bookTableAgain, robotelos.Mention(groupAgent(t, c))); err != nil {
		t.Fatal(err)
	}
	w.eventually("the second question to be open", func() bool { return w.openApprovals() == 1 })
	his.hear("yes or no")
	if _, told := w.approvalFacts()[narrator.DataDoneBefore]; told {
		t.Error("another person is told that it was done before")
	}
	if err := w.decideAs(bob.ID, "APPROVE", "evt_bob"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the second run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 2
	})
	if made, _ := w.rest.Counts(); made != 2 {
		t.Errorf("%d tables, want one for each person", made)
	}
}
