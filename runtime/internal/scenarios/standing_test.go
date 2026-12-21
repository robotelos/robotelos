//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Standing goals (epic #592, M3): a goal that is kept. Every period a slot falls due and asks for the same piece of work, an ordinary
// run. These are the scenarios that need more than a conversation to show: several engines at once, and an absence of all of them.

// briefPlan is the work of one slot: read something once, say what was read. Nothing watches; the slot repeats it.
func briefPlan() string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Brief me on the camera price",
	  "successCriteria":[{"key":"seen","fact":"price.now","op":"exists"}]},
	  "steps":[{"key":"read","capability":"shop.price.get","input":{"product":"camera"},"dependsOn":[],"produces":{"price.now":"price"}}]}`
}

// briefItemPlan is briefPlan for an item of a catalogue.
func briefItemPlan() string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Tell me the status of the permit",
	  "successCriteria":[{"key":"seen","fact":"item.seen","op":"exists"}]},
	  "steps":[{"key":"read","capability":"catalog.item.get","input":{"item":"permit"},"dependsOn":[],"produces":{"item.seen":"status"}}]}`
}

// briefAfterWait is a slot's work that takes a while: wait for a time, then read.
func briefAfterWait(until, capability, input, fact, field string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Brief me",
	  "successCriteria":[{"key":"seen","fact":"` + fact + `","op":"exists"}]},
	  "steps":[{"key":"hold","capability":"time.wait","input":{},"dependsOn":[],"watch":{"until":"` + until + `"}},
	           {"key":"read","capability":"` + capability + `","input":` + input + `,"dependsOn":["hold"],"produces":{"` + fact + `":"` + field + `"}}]}`
}

// stand makes a standing goal in the conversation of a started client.
func (w *world) stand(id, conv string, every, until time.Duration, tune func(*engine.Standing)) {
	w.t.Helper()
	s := engine.Standing{ID: id, AccountID: alice.Account, ConversationID: conv, AgentID: "concierge", Text: "Brief me on the camera price",
		Every: every, Until: time.Now().Add(until)}
	if tune != nil {
		tune(&s)
	}
	if _, err := engine.Stand(w.ctx, w.appDB(), s); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) slots(id, decision string) int {
	return w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1 AND decision = $2`, id, decision)
}

// SG2: three engines, a budget of four slots at one a second. Each slot has one run, each run reads once and is told once, whichever
// engine did it, and when the budget is spent the goal pauses and tells the person once.
func TestSG2_ManyEnginesMakeExactlyOneRunPerSlot(t *testing.T) {
	shop := &Source{Answers: prices(900)}
	w := watchWorld(t, briefPlan(), shop)
	for i := 1; i <= 3; i++ {
		w.start(w.engine(fmt.Sprintf("engine-%d", i), engine.Hooks{}))
	}
	conv, err := w.client.Start(w.ctx, "concierge", "Briefings")
	if err != nil {
		t.Fatal(err)
	}
	w.stand("std_sg2", conv.ID(), time.Second, time.Minute, func(s *engine.Standing) { s.MaxSlots = 4 })
	w.eventually("the budget to be spent", func() bool {
		return w.str(`SELECT status FROM robotelos_standing_goals WHERE standing_id = 'std_sg2'`) == "PAUSED"
	})
	w.eventually("every slot's run to be done", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 4
	})
	time.Sleep(1500 * time.Millisecond) // a fifth slot would show now
	if n := w.slots("std_sg2", "SPAWNED"); n != 4 {
		t.Errorf("%d slots made a run, want 4", n)
	}
	if n := w.count(`SELECT count(DISTINCT slot) FROM robotelos_standing_slots WHERE standing_id = 'std_sg2' AND slot BETWEEN 1 AND 4 AND decision = 'SPAWNED'`); n != 4 {
		t.Errorf("slots 1 to 4 were not each made once: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request::jsonb ->> 'trigger_event_id' LIKE 'standing/std_sg2/%' AND request::jsonb -> 'notice' IS NULL`); n != 4 {
		t.Errorf("%d runs of slots, want 4", n)
	}
	// The runs of a schedule and its notices are background work: nobody waits for them (robotelos/robotelos#772).
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request::jsonb ->> 'trigger_event_id' LIKE 'standing/std_sg2/%' AND request::jsonb ->> 'class' IS DISTINCT FROM 'background'`); n != 0 {
		t.Errorf("%d runs of the standing goal are not background work", n)
	}
	if shop.Reads() != 4 || w.model.Calls() != 4 {
		t.Errorf("%d reads and %d planning calls, want 4 each", shop.Reads(), w.model.Calls())
	}
	told := 0
	for _, text := range w.said(w.attach(alice, conv.ID())) {
		if strings.Contains(text, "used up") {
			told++
		}
	}
	if told != 1 || w.slots("std_sg2", "SKIPPED_BUDGET") != 1 {
		t.Errorf("the budget was told %d times, %d slots were refused; want 1 each", told, w.slots("std_sg2", "SKIPPED_BUDGET"))
	}
	if got := w.str(`SELECT end_reason FROM robotelos_standing_goals WHERE standing_id = 'std_sg2'`); got != "budget" {
		t.Errorf("end reason %q, want budget", got)
	}
}

// A run of a slot that was cancelled does not hold later slots back: only a run that still works does.
func TestSG_CancelledSlotDoesNotBlockTheNext(t *testing.T) {
	shop := &Source{Answers: prices(900)}
	w := watchWorld(t, briefAfterWait(inSeconds(60), "shop.price.get", `{"product":"camera"}`, "price.now", "price"), shop)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Briefings")
	if err != nil {
		t.Fatal(err)
	}
	w.stand("std_cancel", conv.ID(), time.Second, time.Minute, func(s *engine.Standing) { s.CatchUp = engine.CatchUpAll })
	w.eventually("slot 1 to be made and slot 2 to be skipped", func() bool {
		return w.slots("std_cancel", "SPAWNED") == 1 && w.slots("std_cancel", "SKIPPED_OVERLAP") >= 1
	})
	w.exec(`UPDATE robotelos_engine_runs SET status = 'CANCELLED', wake_at = NULL WHERE request::jsonb ->> 'trigger_event_id' = 'standing/std_cancel/1'`)
	w.eventually("the next slot to be made after the cancel", func() bool { return w.slots("std_cancel", "SPAWNED") >= 2 })
}
