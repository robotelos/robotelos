//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Standing goals that events start (ADR 0052 decisions 7 and 8, robotelos/robotelos#836, plan 3.27). A standing goal names observation
// keys instead of a time: each new event about one of them, within the horizon, decides one slot, keyed by the event's key and version,
// and the slot's run is an ordinary background run that plans the task of the goal. At most so many runs a day are made; an event beyond
// is a skipped slot, told once per streak. Two unrelated sources each: a restaurant and a taxi company, a shop price and a permit office.

// standOn makes a standing goal that events about the keys start, in the conversation of a started client.
func (w *world) standOn(id, conv, text string, keys []string, tune func(*engine.Standing)) {
	w.t.Helper()
	s := engine.Standing{
		ID: id, AccountID: alice.Account, ConversationID: conv, AgentID: "concierge", Text: text, On: keys, Until: time.Now().Add(24 * time.Hour),
		Origin: engine.Origin{Subject: alice.ID},
	}
	if tune != nil {
		tune(&s)
	}
	if _, err := engine.Stand(w.ctx, w.appDB(), s); err != nil {
		w.t.Fatal(err)
	}
}

// event is a new version of what a source says about a key.
func event(key string, version int64) engine.Observation {
	return engine.Observation{Key: key, Version: version, Value: []byte(`{"changed":true}`), Source: "source"}
}

// eventSlotsOnce checks the ledger of a goal that events start: the slots are numbered 1..n without a gap, each event decided at most
// one slot, each slot that made a run has exactly one run and no run of the goal belongs to no slot.
func (w *world) eventSlotsOnce(id string) {
	w.t.Helper()
	if n, top := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1`, id),
		w.count(`SELECT COALESCE(max(slot), 0) FROM robotelos_standing_slots WHERE standing_id = $1`, id); n != top {
		w.t.Errorf("%d slots decided but the highest is %d: a slot was lost", n, top)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1 AND event_key IS NULL`, id); n != 0 {
		w.t.Errorf("%d slots of the goal name no event", n)
	}
	if n := w.count(`SELECT count(*) FROM (SELECT event_key, event_version FROM robotelos_standing_slots WHERE standing_id = $1
		GROUP BY 1, 2 HAVING count(*) > 1) d`, id); n != 0 {
		w.t.Errorf("%d events decided more than one slot", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots s WHERE standing_id = $1 AND decision = 'SPAWNED'
		AND (SELECT count(*) FROM robotelos_engine_runs r WHERE r.run_id = s.run_id) <> 1`, id); n != 0 {
		w.t.Errorf("%d made slots have no run or more than one", n)
	}
	if spawned, runs := w.slots(id, "SPAWNED"), w.count(`SELECT count(*) FROM robotelos_engine_runs
		WHERE request::jsonb -> 'slot' ->> 'standing' = $1`, id); spawned != runs {
		w.t.Errorf("%d slots made a run but the goal has %d runs: a run belongs to no slot", spawned, runs)
	}
}

// askingCatalog is the catalog of the restaurant and the taxi company where both bookings need a yes.
func askingCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	for i := range defs {
		if defs[i].ID == "restaurant.reserve" || defs[i].ID == "taxi.book" {
			defs[i].RequiresApproval = true
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

const taxiAnswer = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi at 18:00"},
  "steps":[{"key":"taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:00"}}]}`

// Q1: an event starts a round that would book. The round is unattended, so it asks and books nothing until the person says yes; the
// same event again starts nothing; the yes books once.
func TestQ1_AnEventStartsARoundThatAsksBeforeBooking(t *testing.T) {
	for _, c := range []struct {
		name, text, key, answer string
		provider                func(*world) *Restaurant
	}{
		{"table", "Book a table for two at 19:00", "tables/luigi", ReserveAnswer, func(w *world) *Restaurant { return w.rest }},
		{"taxi", "Book a taxi for 18:00", "taxis/airport", taxiAnswer, func(w *world) *Restaurant { return w.taxi }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, c.answer)
			w.catalog = askingCatalog(t)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv, err := w.client.Start(w.ctx, "concierge", "Watching")
			if err != nil {
				t.Fatal(err)
			}
			id := "std_q1_" + c.name
			w.standOn(id, conv.ID(), c.text, []string{c.key}, nil)
			if got := w.observe(event(c.key, 1)); !got.Applied || got.Started != 1 {
				t.Fatalf("the event: %+v, want it kept and one round", got)
			}
			w.eventually("the round to ask", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
			})
			if again := w.observe(event(c.key, 1)); again.Applied || again.Started != 0 {
				t.Errorf("the same event again: %+v, want nothing", again)
			}
			time.Sleep(500 * time.Millisecond) // a booking sent before the yes would show now
			p := c.provider(w)
			if n, _ := p.Counts(); n != 0 {
				t.Fatalf("%d bookings before the yes, want none", n)
			}
			if err := w.decide("APPROVE", "evt_q1_yes"); err != nil {
				t.Fatal(err)
			}
			w.eventually("the round to be achieved", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			if n, _ := p.Counts(); n != 1 {
				t.Errorf("%d bookings after the yes, want 1", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request::jsonb -> 'slot' ->> 'standing' = $1 AND request::jsonb ->> 'class' = 'background'`, id); n != 1 {
				t.Errorf("%d background rounds, want 1", n)
			}
			w.eventSlotsOnce(id)
		})
	}
}

// Q2: at most one round a day. Several new events on one Friday make one round; the next is skipped and told once, and the ones after
// it are skipped silently, also after the engine was replaced. A day later the next event makes a round again.
func TestQ2_OneRoundADayAcrossARestart(t *testing.T) {
	for _, c := range []struct {
		name, plan, capability, key string
		read                        func() *Source
	}{
		{"price", briefPlan(), "shop.price.get", "price/camera", func() *Source { return &Source{Answers: prices(900, 880)} }},
		{"permit", briefItemPlan(), "catalog.item.get", "permit/42", func() *Source {
			return &Source{Answers: []string{`{"status":"in_review"}`, `{"status":"granted"}`}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := c.read()
			w, conv := standingRig(t, c.plan, map[string]engine.Provider{c.capability: src})
			id := "std_q2_" + c.name
			w.standOn(id, conv, "Tell me about "+c.key, []string{c.key}, func(s *engine.Standing) { s.MaxPerPeriod = 1 })
			ctx, cancel := context.WithCancel(w.ctx)
			first := w.engine("engine-1", engine.Hooks{})
			done := make(chan error, 1)
			go func() { done <- first.Run(ctx) }()
			stop := func() {
				cancel()
				if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
					t.Errorf("the first engine ended with %v", err)
				}
			}
			if got := w.observe(event(c.key, 1)); got.Started != 1 {
				t.Fatalf("the first event: %+v, want one round", got)
			}
			w.eventually("the first round to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			if got := w.observe(event(c.key, 2)); !got.Applied || got.Started != 0 {
				t.Errorf("the second event: %+v, want it kept and no round", got)
			}
			stop() // the engine is replaced; the limit is in the ledger, not in the engine
			w.start(w.engine("engine-2", engine.Hooks{}))
			if got := w.observe(event(c.key, 3)); got.Started != 0 {
				t.Errorf("the third event: %+v, want no round", got)
			}
			w.eventually("the limit to be told", func() bool { return w.saidTimes(nil, "as often as you allowed") >= 1 })
			if n := w.slots(id, "SKIPPED_LIMIT"); n != 2 {
				t.Errorf("%d slots skipped by the limit, want 2", n)
			}
			// The round and the notice have ended, so that the next event is held back by nothing but the limit.
			w.eventually("the round and the notice to end", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status NOT IN ('COMPLETED', 'CANCELLED')`) == 0
			})
			// A day later: the round of the first event is older than the period of the limit.
			w.exec(`UPDATE robotelos_standing_slots SET due_at = due_at - interval '25 hours' WHERE standing_id = $1`, id)
			if got := w.observe(event(c.key, 4)); got.Started != 1 {
				t.Errorf("the event a day later: %+v, want one round", got)
			}
			w.eventually("the second round to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 2
			})
			time.Sleep(500 * time.Millisecond) // a round too many would show now
			if src.Reads() != 2 || w.model.Calls() != 2 {
				t.Errorf("%d reads and %d planning calls, want 2 each", src.Reads(), w.model.Calls())
			}
			if n := w.saidTimes(nil, "as often as you allowed"); n != 1 {
				t.Errorf("the limit was told %d times, want once per streak", n)
			}
			if n := w.saidTimes(nil, "Done:"); n != 2 {
				t.Errorf("the person heard Done %d times, want 2", n)
			}
			w.eventSlotsOnce(id)
		})
	}
}

// Q3: what starts no round. An event about a key the goal does not name, of another account, an older version, after the horizon and
// while the person paused the goal: none decides a slot, and none calls a model or a source.
func TestQ3_OnlyANewEventOfANamedKeyWithinTheHorizonStartsARound(t *testing.T) {
	shop := &Source{Answers: prices(900)}
	w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{"shop.price.get": shop})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.standOn("std_q3", conv, "Tell me the camera price", []string{"price/camera", "price/lens"}, nil)
	if got := w.observe(event("price/lens", 5)); got.Started != 1 {
		t.Fatalf("an event of the second key: %+v, want one round", got)
	}
	w.eventually("the round to be done", func() bool { return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1 })
	for name, o := range map[string]engine.Observation{
		"another key":     event("price/tripod", 1),
		"another account": {AccountID: "acct_other", Key: "price/camera", Version: 1, Source: "source"},
		"an older one":    event("price/lens", 4),
		"the same one":    event("price/lens", 5),
	} {
		if got := w.observe(o); got.Started != 0 {
			t.Errorf("%s: %+v, want no round", name, got)
		}
	}
	// The ledger keeps the event even when the record of the observation is gone: the same event again decides nothing.
	w.exec(`DELETE FROM robotelos_observations WHERE key = 'price/lens'`)
	if got := w.observe(event("price/lens", 5)); got.Started != 0 {
		t.Errorf("the same event after its record was gone: %+v, want no round", got)
	}
	// A paused goal and one past its horizon start nothing, also when another goal keeps the event of the same key.
	w.standOn("std_q3_keeps", conv, "Keep the camera price", []string{"price/camera"}, func(s *engine.Standing) { s.Overlap = engine.OverlapQueue })
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person' WHERE standing_id = 'std_q3'`)
	if got := w.observe(event("price/camera", 7)); got.Started != 1 {
		t.Errorf("an event while one goal is paused: %+v, want the round of the other only", got)
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'ACTIVE', end_reason = '', until_at = now() - interval '1 second' WHERE standing_id = 'std_q3'`)
	if got := w.observe(event("price/camera", 8)); got.Started != 1 {
		t.Errorf("an event after the horizon of one goal: %+v, want the round of the other only", got)
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'ENDED', end_reason = 'person' WHERE standing_id = 'std_q3_keeps'`)
	w.exec(`UPDATE robotelos_standing_goals SET until_at = now() + interval '1 hour' WHERE standing_id = 'std_q3'`)
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person' WHERE standing_id = 'std_q3'`)
	if got := w.observe(event("price/camera", 9)); got.Applied || got.Started != 0 {
		t.Errorf("an event while paused: %+v, want it dropped and no round", got)
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'ACTIVE', end_reason = '', until_at = now() - interval '1 second', next_slot_at = now() - interval '1 second' WHERE standing_id = 'std_q3'`)
	if got := w.observe(event("price/camera", 10)); got.Applied || got.Started != 0 {
		t.Errorf("an event after the horizon: %+v, want it dropped and no round", got)
	}
	w.eventually("the goal to end at its horizon", func() bool {
		return w.str(`SELECT status || '/' || end_reason FROM robotelos_standing_goals WHERE standing_id = 'std_q3'`) == "ENDED/until"
	})
	w.eventually("every round to be done", func() bool { return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 3 })
	time.Sleep(300 * time.Millisecond)
	if shop.Reads() != 3 || w.model.Calls() != 3 {
		t.Errorf("%d reads and %d planning calls, want 3 each: the first round and two of the other goal", shop.Reads(), w.model.Calls())
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = 'std_q3'`); n != 1 {
		t.Errorf("%d slots, want the one of the first event", n)
	}
	w.eventSlotsOnce("std_q3")
	w.eventSlotsOnce("std_q3_keeps")
}

// Q4: the same event delivered by many gateways at once, and new events racing each other: each new event decides one slot, none twice,
// none lost, and the limit holds however the events interleave.
func TestQ4_EventsThatRaceDecideEachSlotOnce(t *testing.T) {
	for _, c := range []struct{ name, key string }{{"price", "price/camera"}, {"permit", "permit/42"}} {
		t.Run(c.name, func(t *testing.T) {
			w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{"shop.price.get": &Source{Answers: prices(900)}})
			id := "std_q4_" + c.name
			w.standOn(id, conv, "Tell me about "+c.key, []string{c.key}, func(s *engine.Standing) {
				s.MaxPerPeriod, s.Overlap = 3, engine.OverlapQueue
			})
			var wg sync.WaitGroup
			started := make(chan int, 64)
			failed := make(chan error, 64)
			db := pgtest.OpenDB(t, w.sch.Engine, 32)
			for v := range int64(8) {
				for range 4 { // every event four times, as four gateways would
					wg.Go(func() {
						o := event(c.key, v+1)
						o.AccountID = alice.Account
						got, err := engine.Observe(w.ctx, db, o)
						if err != nil {
							failed <- err
						}
						started <- got.Started
					})
				}
			}
			wg.Wait()
			close(started)
			close(failed)
			for err := range failed {
				t.Error(err)
			}
			total := 0
			for n := range started {
				total += n
			}
			// Versions that came after a newer one are older and decide nothing, so fewer than eight slots may be decided; the limit
			// makes three rounds at most, and never more than one per event.
			slots := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1`, id)
			if total != w.slots(id, "SPAWNED") || total > 3 || total < 1 {
				t.Errorf("%d rounds started, %d slots made one; want the same, from 1 to 3", total, w.slots(id, "SPAWNED"))
			}
			if slots < 1 || slots > 8 || slots != total+w.slots(id, "SKIPPED_LIMIT") {
				t.Errorf("%d slots, %d rounds and %d skipped by the limit", slots, total, w.slots(id, "SKIPPED_LIMIT"))
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request::jsonb ->> 'notice' IS NOT NULL`); n > 1 {
				t.Errorf("%d notices, want at most one for the streak", n)
			}
			w.eventSlotsOnce(id)
		})
	}
}

// QP: the planner sets up a goal that events start, from the keys the request writes, and tells the person without the keys; an event
// then makes its round.
func TestQP_ThePlannerSetsUpAGoalThatEventsStart(t *testing.T) {
	request := "Each time permit/42 changes, tell me its status, at most twice a day"
	w := newWorld(t, standingAnswerOf(`{"task":"Tell me the status of the permit","on":["permit/42"],"maxPerDay":2}`), briefItemPlan())
	w.catalog = watchCatalog(t)
	w.providers = map[string]engine.Provider{"catalog.item.get": &Source{Answers: []string{`{"status":"granted"}`}}}
	w.interp.On(request, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask(request, "Set up:")
	if last := said[len(said)-1]; !strings.Contains(last, "each time it changes") || !strings.Contains(last, "2 times a day") {
		t.Errorf("the person was told %q, want the events and the limit", last)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_goals WHERE trigger_keys = ARRAY['permit/42'] AND max_per_period = 2
		AND limit_period_seconds = 86400 AND every_seconds IS NULL AND calendar IS NULL AND catch_up_window_seconds = 0 AND next_slot_at = until_at`); n != 1 {
		t.Fatalf("%d goals that events of the permit start, want 1", n)
	}
	if got := w.observe(event("permit/42", 1)); got.Started != 1 {
		t.Fatalf("the event: %+v, want one round", got)
	}
	w.eventually("the round to be done", func() bool { return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1 })
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request::jsonb ->> 'text' = 'Tell me the status of the permit' AND request::jsonb -> 'slot' IS NOT NULL`); n != 1 {
		t.Errorf("%d rounds ask for the task, want 1", n)
	}
	list, err := engine.ListStanding(w.ctx, pgtest.OpenDB(t, w.sch.Engine, 2), alice.Account, w.str(`SELECT conversation_id FROM robotelos_standing_goals`))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || fmt.Sprint(list[0].On) != "[permit/42]" || fmt.Sprint(list[0].Limit["runs"]) != "2" {
		t.Errorf("listed %+v, want the keys and the limit", list)
	}
}
