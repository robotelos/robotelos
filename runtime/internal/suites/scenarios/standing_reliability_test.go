//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Reliable schedules (robotelos/robotelos#824, ADR 0052 decision 10): a slot of a standing goal is never made twice and never lost,
// whatever the engines do, and a round that is too late or follows a failed one is not made but told once. These tests hold the
// guarantees of the pattern that Temporal and DBOS share: at-least-once scheduling made exactly-once by a key of the schedule and the
// due time, here the pair (standing_id, slot) and the run id derived from it.

// standingRig is a world with a standing goal in a started conversation.
func standingRig(t *testing.T, plan string, providers map[string]engine.Provider) (*world, string) {
	t.Helper()
	w := newWorld(t, plan)
	w.catalog = watchCatalog(t)
	w.providers = providers
	conv, err := w.client.Start(w.ctx, "concierge", "Briefings")
	if err != nil {
		t.Fatal(err)
	}
	return w, conv.ID()
}

// noSlotTwiceNorLost checks the ledger of a standing goal: the slots are numbered 1..n without a gap and each was decided once, each
// slot that made a run has exactly one run, no run of the goal belongs to no slot, and the due times follow the period.
func (w *world) noSlotTwiceNorLost(id string, every time.Duration) {
	w.t.Helper()
	if n, top := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1`, id),
		w.count(`SELECT COALESCE(max(slot), 0) FROM robotelos_standing_slots WHERE standing_id = $1`, id); n != top {
		w.t.Errorf("%d slots decided but the highest is %d: a slot was lost", n, top)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots s WHERE standing_id = $1 AND decision = 'SPAWNED'
		AND (SELECT count(*) FROM robotelos_engine_runs r WHERE r.run_id = s.run_id) <> 1`, id); n != 0 {
		w.t.Errorf("%d made slots have no run or more than one", n)
	}
	if spawned, runs := w.slots(id, "SPAWNED"), w.count(`SELECT count(*) FROM robotelos_engine_runs
		WHERE request::jsonb -> 'slot' ->> 'standing' = $1`, id); spawned != runs {
		w.t.Errorf("%d slots made a run but the goal has %d runs: a run belongs to no slot", spawned, runs)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots a JOIN robotelos_standing_slots b
		ON b.standing_id = a.standing_id AND b.slot = a.slot + 1
		WHERE a.standing_id = $1 AND b.due_at - a.due_at <> make_interval(secs => $2)`, id, every.Seconds()); n != 0 {
		w.t.Errorf("%d pairs of slots are not one period apart", n)
	}
}

// SR1: the engine dies inside the decision about a slot, after the run was made and before the commit. Nothing of it is kept, and the
// next engine makes the slot exactly once: one run, one read, one message.
func TestSR1_ACrashInsideTheSlotDecisionKeepsNothingAndTheNextEngineMakesTheSlotOnce(t *testing.T) {
	shop := &Source{Answers: prices(900)}
	w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{"shop.price.get": shop})
	w.stand("std_sr1", conv, time.Hour, 24*time.Hour, func(s *engine.Standing) { s.MaxSlots = 1 })
	w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() - interval '1 second' WHERE standing_id = 'std_sr1'`)
	var crashed sync.Once
	died := w.start(w.engine("engine-1", engine.Hooks{BeforeStandingCommit: func(string) error {
		err := error(nil)
		crashed.Do(func() { err = engine.ErrCrash })
		return err
	}}))
	if err := <-died; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("the first engine ended with %v, want the crash", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = 'std_sr1'`); n != 0 {
		t.Fatalf("%d slots were kept from the crashed decision", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 0 {
		t.Fatalf("%d runs were kept from the crashed decision", n)
	}
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the slot's run to be done", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	time.Sleep(500 * time.Millisecond) // a second run would show now
	if n := w.slots("std_sr1", "SPAWNED"); n != 1 || shop.Reads() != 1 {
		t.Errorf("%d slots made a run and %d reads, want 1 each", n, shop.Reads())
	}
	w.noSlotTwiceNorLost("std_sr1", time.Hour)
	if n := w.saidTimes(nil, "Done:"); n != 1 {
		t.Errorf("the person was told %d times, want once", n)
	}
}

// SR2: three engines come and go while a schedule runs, and some die inside a slot decision. Every due slot is decided once, in order
// and without a gap; each made slot has one run, one read and one message; the budget ends it and is told once.
func TestSR2_EnginesThatComeAndGoNeitherRepeatNorLoseASlot(t *testing.T) {
	for _, c := range []struct {
		name, plan, capability, said string
		read                         func() *Source
	}{
		{"price", briefPlan(), "shop.price.get", "camera price", func() *Source { return &Source{Answers: prices(900)} }},
		{"permit", briefItemPlan(), "catalog.item.get", "permit", func() *Source { return &Source{Answers: []string{`{"status":"granted"}`}} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			const budget = 10
			src := c.read()
			w, conv := standingRig(t, c.plan, map[string]engine.Provider{c.capability: src})
			id := "std_sr2_" + c.name
			w.stand(id, conv, time.Second, time.Minute, func(s *engine.Standing) {
				s.MaxSlots, s.CatchUp, s.Overlap, s.Text = budget, engine.CatchUpAll, engine.OverlapQueue, "Tell me the "+c.said
			})
			rng := rand.New(rand.NewPCG(824, uint64(len(c.name))))
			var mu sync.Mutex
			decisions := 0
			crashEveryThird := func(string) error { // dies inside every third decision, on whichever engine makes it
				mu.Lock()
				defer mu.Unlock()
				decisions++
				if decisions%3 == 0 {
					return engine.ErrCrash
				}
				return nil
			}
			type running struct {
				stop func()
				done <-chan error
			}
			engines := map[int]*running{}
			start := func(i, gen int) {
				e := w.engine(fmt.Sprintf("engine-%d-%d", i, gen), engine.Hooks{BeforeStandingCommit: crashEveryThird})
				ctx, cancel := context.WithCancel(w.ctx)
				done := make(chan error, 1)
				go func() { done <- e.Run(ctx) }()
				stop := func() {
					cancel()
					if err := <-done; err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, engine.ErrCrash) {
						t.Errorf("an engine ended with %v", err)
					}
				}
				engines[i] = &running{stop: stop, done: done}
			}
			for gen := 0; w.str(`SELECT status FROM robotelos_standing_goals WHERE standing_id = $1`, id) == "ACTIVE"; gen++ {
				if gen > 400 {
					t.Fatal("the budget was not spent")
				}
				for i := range 3 {
					r := engines[i]
					if r == nil {
						if rng.IntN(2) == 0 || len(engines) == 0 {
							start(i, gen)
						}
						continue
					}
					select {
					case err := <-r.done: // it died inside a decision
						if !errors.Is(err, engine.ErrCrash) {
							t.Errorf("an engine ended with %v, want the crash", err)
						}
						delete(engines, i)
					default:
						if rng.IntN(4) == 0 {
							r.stop()
							delete(engines, i)
						}
					}
				}
				if len(engines) == 0 {
					start(0, gen)
				}
				time.Sleep(time.Duration(150+rng.IntN(250)) * time.Millisecond)
			}
			for _, r := range engines {
				r.stop()
			}
			w.start(w.engine("engine-last", engine.Hooks{}))
			w.eventually("every made slot's run to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == budget
			})
			// The word that the budget is used up is a run of its own: an engine that was stopped with it leaves it to the last one, when
			// its lease ends.
			w.eventually("the person to be told of the budget", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%used up%'`) > 0
			})
			time.Sleep(time.Second) // a slot past the budget would show now
			if decisions < 3 {
				t.Errorf("only %d decisions were made, so no engine died inside one", decisions)
			}
			if n := w.slots(id, "SPAWNED"); n != budget {
				t.Errorf("%d slots made a run, want %d", n, budget)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1 AND decision NOT IN ('SPAWNED', 'SKIPPED_BUDGET')`, id); n != 0 {
				t.Errorf("%d slots were skipped for another reason than the budget", n)
			}
			w.noSlotTwiceNorLost(id, time.Second)
			// Each run reads once to its end. A read is a query that may be repeated: an engine stopped after the call and before it
			// kept the result reads again on the next engine, so the source may be called more often, never less.
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/read' AND state = 'SUCCEEDED'`); n != budget {
				t.Errorf("%d reads kept, want %d", n, budget)
			}
			if src.Reads() < budget {
				t.Errorf("%d reads, want at least %d", src.Reads(), budget)
			}
			said := w.said(w.attach(alice, conv))
			done, used := 0, 0
			for _, text := range said {
				if strings.HasPrefix(text, "Done:") {
					done++
				}
				if strings.Contains(text, "used up") {
					used++
				}
			}
			if done != budget || used != 1 {
				t.Errorf("the person was told %d results and the budget %d times, want %d and 1", done, used, budget)
			}
		})
	}
}

// SR3: a round found later than the catch-up window is not made, the schedule moves on and the person is told once; a round found
// within the window is made. Two sources.
func TestSR3_ARoundFoundTooLateIsSkippedAndToldOnce(t *testing.T) {
	for _, c := range []struct {
		name, plan, capability string
		read                   func() *Source
	}{
		{"price", briefPlan(), "shop.price.get", func() *Source { return &Source{Answers: prices(900)} }},
		{"permit", briefItemPlan(), "catalog.item.get", func() *Source { return &Source{Answers: []string{`{"status":"granted"}`}} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := c.read()
			w, conv := standingRig(t, c.plan, map[string]engine.Provider{c.capability: src})
			for _, id := range []string{"std_late", "std_in_time"} {
				w.stand(id, conv, 4*time.Hour, 48*time.Hour, func(s *engine.Standing) { s.CatchUpWindow, s.Text = time.Hour, s.Text+" ("+id+")" })
			}
			// Both engines were away: one round is two hours late, the other ten minutes.
			w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() - interval '2 hours' WHERE standing_id = 'std_late'`)
			w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() - interval '10 minutes' WHERE standing_id = 'std_in_time'`)
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.eventually("both rounds to be decided", func() bool {
				return w.slots("std_late", "SKIPPED_LATE") == 1 && w.slots("std_in_time", "SPAWNED") == 1
			})
			w.eventually("the round in time to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			if src.Reads() != 1 {
				t.Errorf("%d reads, want 1: the late round read", src.Reads())
			}
			if n := w.count(`SELECT count(*) FROM robotelos_standing_goals WHERE standing_id = 'std_late' AND status = 'ACTIVE' AND next_slot_at > now()`); n != 1 {
				t.Error("the late schedule did not move on")
			}
			w.eventually("the late round to be told", func() bool { return w.saidTimes(nil, "too late") >= 1 })
			time.Sleep(300 * time.Millisecond)
			if n := w.saidTimes(nil, "too late"); n != 1 {
				t.Errorf("the late round was told %d times, want once", n)
			}
			w.noSlotTwiceNorLost("std_late", 4*time.Hour)
			w.noSlotTwiceNorLost("std_in_time", 4*time.Hour)
		})
	}
}

// SR4: a round that fails pauses the schedule: the next slot is not made, the goal is PAUSED for failure, and the person is told once.
func TestSR4_AFailedRoundPausesTheScheduleAndTellsOnce(t *testing.T) {
	for _, c := range []struct {
		name, plan, capability string
	}{
		{"price", briefPlan(), "shop.price.get"},
		{"permit", briefItemPlan(), "catalog.item.get"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := &Source{Answers: prices(900), Failing: 1000}
			w, conv := standingRig(t, c.plan, map[string]engine.Provider{c.capability: src})
			w.stand("std_fail", conv, time.Second, time.Minute, func(s *engine.Standing) { s.CatchUp, s.Overlap = engine.CatchUpAll, engine.OverlapQueue })
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.eventually("the schedule to pause", func() bool {
				return w.str(`SELECT status || '/' || end_reason FROM robotelos_standing_goals WHERE standing_id = 'std_fail'`) == "PAUSED/failure"
			})
			time.Sleep(1500 * time.Millisecond) // a round after the pause would show now
			if n := w.slots("std_fail", "SPAWNED"); n != 1 {
				t.Errorf("%d rounds were made, want 1: the failed one", n)
			}
			if n := w.slots("std_fail", "SKIPPED_FAILED"); n != 1 {
				t.Errorf("%d slots were skipped after the failure, want 1", n)
			}
			w.eventually("the pause to be told", func() bool { return w.saidTimes(nil, "did not work") >= 1 })
			time.Sleep(300 * time.Millisecond)
			if n := w.saidTimes(nil, "did not work"); n != 1 {
				t.Errorf("the pause was told %d times, want once", n)
			}
			w.noSlotTwiceNorLost("std_fail", time.Second)
		})
	}
}

// SR5: with jitter, the slot is decided on time and once; only its run waits, by the delay derived from the slot (1011 s for slot 1 of
// std_jit with an hour of jitter), and then makes one read and one message. Two sources.
func TestSR5_JitterDelaysTheRunNotTheDecision(t *testing.T) {
	for _, c := range []struct {
		name, plan, capability string
		read                   func() *Source
	}{
		{"price", briefPlan(), "shop.price.get", func() *Source { return &Source{Answers: prices(900)} }},
		{"permit", briefItemPlan(), "catalog.item.get", func() *Source { return &Source{Answers: []string{`{"status":"granted"}`}} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := c.read()
			w, conv := standingRig(t, c.plan, map[string]engine.Provider{c.capability: src})
			w.stand("std_jit", conv, 4*time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Jitter = time.Hour; s.MaxSlots = 1 })
			w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() WHERE standing_id = 'std_jit'`)
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.eventually("the slot to be decided", func() bool { return w.slots("std_jit", "SPAWNED") == 1 })
			if delay := w.count(`SELECT round(extract(epoch FROM r.wake_at - s.decided_at))::int
				FROM robotelos_standing_slots s JOIN robotelos_engine_runs r ON r.run_id = s.run_id WHERE s.standing_id = 'std_jit'`); delay != 1011 {
				t.Errorf("the run waits %ds after the decision, want the slot's 1011s", delay)
			}
			time.Sleep(time.Second)
			if src.Reads() != 0 || w.model.Calls() != 0 {
				t.Fatalf("%d reads and %d planning calls before the run is due, want none", src.Reads(), w.model.Calls())
			}
			w.exec(`UPDATE robotelos_engine_runs SET wake_at = now()`) // the delay has passed
			w.eventually("the round to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			if src.Reads() != 1 || w.saidTimes(nil, "Done:") != 1 {
				t.Errorf("%d reads and %d messages, want 1 each", src.Reads(), w.saidTimes(nil, "Done:"))
			}
			w.noSlotTwiceNorLost("std_jit", 4*time.Hour)
		})
	}
}
