//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The things that capabilities make (ADR 0059 slice 1, robotelos/robotelos#980, plan 3.53): each result of an action whose capability
// declares a thing is kept once, with its type, its owner, its time and the Operation that made it. A result that does not say that
// something was made leaves none, and nobody but the person sees it, through the agent that made it.

const (
	askTableAt = "Book a table for two at 19:00"
	askTaxiAt  = "Book a taxi for 18:00"
	askRemind  = "Remind me at 17:00 to pack the present"
	taxiPlan   = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi at 18:00"},
	  "steps":[{"key":"taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:00","destination":"Bistro Lumen"}}]}`
	remindPlan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind to pack the present"},
	  "steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Pack the present","at":"2030-06-15T17:00:00"}}]}`
)

// tableThenTaxi is one goal that needs both.
const tableThenTaxi = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table and a taxi"},"steps":[
  {"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
  {"key":"taxi","capability":"taxi.book","dependsOn":["reserve"],"input":{"date":"2030-06-15","time":"18:00"}}]}`

// maker is a provider that answers every new request with the same result, under a source of its own.
type maker struct {
	*Restaurant
	source, result string
}

func (m maker) Source() string { return m.source }

func (m maker) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	if _, err := m.Restaurant.Invoke(ctx, c); err != nil {
		return nil, err
	}
	return json.RawMessage(m.result), nil
}

func making(source, result string) maker { return maker{&Restaurant{}, source, result} }

func confirmed(id string) string { return `{"status":"confirmed","reservation_id":"` + id + `"}` }

// things are the things that a reader gets, sorted by type and then by source.
func (w *world) things(by engine.ThingReader) []engine.KeptThing {
	w.t.Helper()
	got, err := engine.Things(w.ctx, pgtest.OpenDB(w.t, w.sch.Engine, 2), by, 50)
	if err != nil {
		w.t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b engine.KeptThing) int {
		return strings.Compare(a.Type+"\x00"+a.Source, b.Type+"\x00"+b.Source)
	})
	return got
}

func (w *world) keptThings() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_things`)
}

var aliceHere = engine.ThingReader{Account: alice.Account, Principal: alice.ID, Agent: "concierge"}

func TestTH1_ATableARideAndAReminderOfThreeGoalsAreThreeThings(t *testing.T) {
	w := newWorld(t, ReserveAnswer, taxiPlan, remindPlan)
	w.zone = "Europe/Berlin"
	w.interp.On(askTaxiAt, InterpretWork).On(askRemind, InterpretWork)
	w.catalog = RestaurantRegistry()
	reminders, err := capabilities.NewReminders(pgtest.OpenDB(t, w.sch.Engine, 2), w.zone)
	if err != nil {
		t.Fatal(err)
	}
	w.providers = map[string]engine.Provider{
		capabilities.RestaurantReserve: making("bistro.example", confirmed("R-1")),
		capabilities.TaxiBook:          making("taxi.example", confirmed("R-1")),
		capabilities.ReminderCreate:    reminders,
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	for _, ask := range []string{askTableAt, askTaxiAt, askRemind} {
		w.ask(ask, "Done:")
	}
	w.eventually("the three goals to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 3
	})

	got := w.things(aliceHere)
	want := []struct{ kind, source, at, capability, values string }{
		{"reminder", "robotelos", "2030-06-15T15:00:00Z", capabilities.ReminderCreate, `{"text":"Pack the present"}`},
		{"reservation", "bistro.example", "2030-06-15T17:00:00Z", capabilities.RestaurantReserve, `{"party_size":2}`},
		{"ride", "taxi.example", "2030-06-15T16:00:00Z", capabilities.TaxiBook, `{"destination":"Bistro Lumen"}`},
	}
	if len(got) != len(want) {
		t.Fatalf("%d things, want %d: %+v", len(got), len(want), got)
	}
	for i, x := range want {
		g := got[i]
		values, _ := json.Marshal(g.Values)
		if g.Type != x.kind || g.Source != x.source || g.Starts.UTC().Format(time.RFC3339) != x.at || !g.Ends.IsZero() || string(values) != x.values {
			t.Errorf("thing %d is %+v with %s, want %+v", i, g, values, x)
		}
		if c := w.str(`SELECT capability FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2 AND state = 'SUCCEEDED'`, g.RunID, g.OpKey); c != x.capability {
			t.Errorf("the %s names an operation of %q, want %s", g.Type, c, x.capability)
		}
	}
	// The table and the ride can be undone by the world: each effect names the thing that its operation made.
	if s := w.str(`SELECT string_agg(e.key || ' ' || t.type, ', ' ORDER BY e.key) FROM robotelos_goal_effects e JOIN robotelos_things t USING (account_id, thing_id, run_id)`); s != "booking/R-1 reservation, taxi/R-1 ride" {
		t.Errorf("effects and things joined by their operation: %q", s)
	}

	// Nobody else reads them, and who does not say who they are reads nothing.
	for who, by := range map[string]engine.ThingReader{
		"another account":  {Account: "acct_2", Principal: alice.ID, Agent: "concierge"},
		"another person":   {Account: alice.Account, Principal: "par_bob", Agent: "concierge"},
		"another agent":    {Account: alice.Account, Principal: alice.ID, Agent: "waiter"},
		"no agent named":   {Account: alice.Account, Principal: alice.ID},
		"no person named":  {Account: alice.Account, Agent: "concierge"},
		"no account named": {Principal: alice.ID, Agent: "concierge"},
	} {
		if leaked := w.things(by); len(leaked) != 0 {
			t.Errorf("%s reads %+v", who, leaked)
		}
	}
}

// The same answer recorded again is the same thing: found again after a crash, or given again to the same request of a second goal.
func TestTH2_AResultThatComesTwiceIsOneThing(t *testing.T) {
	t.Run("found again after a crash", func(t *testing.T) {
		w := newWorld(t, ReserveAnswer)
		crashed := w.start(w.engine("engine-A", crashAt("c/", true)))
		said := make(chan []string, 1)
		go func() { said <- w.ask(askTableAt, "Done:") }()
		if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
			t.Fatalf("engine A stopped with %v", err)
		}
		if n := w.keptThings(); n != 0 {
			t.Fatalf("%d things while the outcome is not known, want none", n)
		}
		w.start(w.engine("engine-B", engine.Hooks{}))
		<-said
		if n := w.keptThings(); n != 1 {
			t.Errorf("%d things, want 1", n)
		}
	})
	t.Run("given to two goals", func(t *testing.T) {
		w := newWorld(t, ReserveAnswer, ReserveAnswer)
		w.providers = map[string]engine.Provider{capabilities.RestaurantReserve: making("bistro.example", confirmed("R-1"))}
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.ask(askTableAt, "Done:")
		first := w.things(aliceHere)
		w.ask(askTableAt, "Done:")
		if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND state = 'SUCCEEDED'`); n != 2 {
			t.Fatalf("%d recorded bookings, want 2: the test would prove nothing", n)
		}
		if got := w.things(aliceHere); len(first) != 1 || len(got) != 1 || got[0].OpKey != first[0].OpKey || got[0].RunID != first[0].RunID {
			t.Errorf("first %+v, then %+v: want one thing that names the operation that made it first", first, got)
		}
		w.eventually("both effects to be kept with the thing", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_goal_effects e JOIN robotelos_things t USING (account_id, thing_id)`) == 2
		})
	})
}

// The first goal books the table and does not end well. The table exists all the same, so its effect is kept (robotelos/robotelos#1006). The
// effect of the second one still leads to the thing that the first one recorded.
func TestTH6_AnEffectFindsItsThingWhenAnotherGoalRecordedItFirst(t *testing.T) {
	w := newWorld(t, tableThenTaxi, ReserveAnswer)
	const both = "Book a table for two at 19:00 and a taxi for 18:00"
	w.interp.On(both, InterpretWork)
	w.providers = map[string]engine.Provider{
		capabilities.RestaurantReserve: making("bistro.example", confirmed("R-1")),
		capabilities.TaxiBook:          making("taxi.example", `{"status":"declined","reservation_id":"T-1"}`),
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	if err := w.converse().conv.Send(w.ctx, both); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if things, effects := w.keptThings(), w.count(`SELECT count(*) FROM robotelos_goal_effects`); things != 1 || effects != 1 {
		t.Fatalf("%d things and %d effects of the goal that was not achieved, want the table and its effect", things, effects)
	}
	w.ask(askTableAt, "Done:")
	w.eventually("the effect of the second goal to name the thing of the first", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goal_effects e JOIN robotelos_things t USING (account_id, thing_id) WHERE e.run_id <> t.run_id`) == 1
	})
	if n := w.keptThings(); n != 1 {
		t.Errorf("%d things, want one table", n)
	}
}

// Two providers number their bookings alike. The source tells them apart, and it alone: two capabilities of one source that name the same
// booking mean one thing.
func TestTH3_TheSameIdentifierOfTwoProvidersIsTwoThings(t *testing.T) {
	for _, c := range []struct {
		name, second string
		want         []string
	}{
		{"two sources", "trattoria.example", []string{"bistro.example", "trattoria.example"}},
		{"one source", "bistro.example", []string{"bistro.example"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, ReserveAnswer, strings.Replace(ReserveAnswer, "restaurant.reserve", "trattoria.reserve", 1))
			catalog := RestaurantCatalog()
			second := catalog[capabilities.RestaurantReserve]
			second.ID = "trattoria.reserve"
			catalog[second.ID] = second
			w.catalog = catalog
			w.providers = map[string]engine.Provider{
				capabilities.RestaurantReserve: making("bistro.example", confirmed("R-1")),
				second.ID:                      making(c.second, confirmed("R-1")),
			}
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.ask(askTableAt, "Done:")
			w.ask(askTableAt, "Done:")
			if n := w.count(`SELECT count(DISTINCT capability) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%' AND state = 'SUCCEEDED'`); n != 2 {
				t.Fatalf("%d capabilities booked, want both", n)
			}
			var sources []string
			for _, x := range w.things(aliceHere) {
				if x.Type != "reservation" || x.ExternalID != "R-1" {
					t.Errorf("a thing %+v, want the reservation R-1", x)
				}
				sources = append(sources, x.Source)
			}
			if !slices.Equal(sources, c.want) {
				t.Errorf("things of %v, want %v", sources, c.want)
			}
		})
	}
}

// Nothing is kept unless a result shows that something was made, that it can be told from others, and whose it is.
func TestTH4_WhatDoesNotSayThatSomethingWasMadeLeavesNoThing(t *testing.T) {
	table := func(p engine.Provider) func(*world) {
		return func(w *world) { w.providers = map[string]engine.Provider{capabilities.RestaurantReserve: p} }
	}
	for _, c := range []struct {
		name  string
		set   func(*world)
		state string // of the booking, when the run rests
	}{
		{"an unknown outcome", func(w *world) { table(&evidenceRestaurant{Restaurant: w.rest, missingProof: true})(w) }, "UNKNOWN"},
		{"a result without its identifier", table(making("bistro.example", `{"status":"confirmed"}`)), "UNKNOWN"},
		{"a result that is no object", table(making("bistro.example", `"confirmed"`)), "UNKNOWN"},
		{"a booking that was not confirmed", table(making("bistro.example", `{"status":"declined","reservation_id":"R-1"}`)), "SUCCEEDED"},
		{"an identifier that is no plain value", table(making("bistro.example", `{"status":"confirmed","reservation_id":["R-1"]}`)), "SUCCEEDED"},
		{"an identifier that is too long", table(making("bistro.example", confirmed(strings.Repeat("R", 201)))), "SUCCEEDED"},
		{"things switched off", func(w *world) { w.noThings = true }, "SUCCEEDED"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, ReserveProposal)
			c.set(w)
			w.start(w.engine("engine-1", engine.Hooks{}))
			if err := w.converse().conv.Send(w.ctx, askTableAt); err != nil {
				t.Fatal(err)
			}
			w.eventually("the run to rest", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'RUNNING'`) == 1
			})
			if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != c.state {
				t.Fatalf("the booking is %s, want %s", got, c.state)
			}
			if n := w.keptThings() + w.count(`SELECT count(*) FROM robotelos_facts WHERE scope_kind = 'resource'`); n != 0 {
				t.Errorf("%d things and values, want none", n)
			}
		})
	}
	t.Run("a run without a principal", func(t *testing.T) {
		w := newWorld(t, ReserveProposal)
		w.start(w.engine("engine-1", engine.Hooks{}))
		_, run := w.submitWithoutStarter(askTableAt)
		w.eventually("the run to complete", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE run_id = $1 AND status = 'COMPLETED'`, run) == 1
		})
		if n, _ := w.rest.Counts(); n != 1 || w.keptThings() != 0 {
			t.Errorf("%d bookings and %d things, want one booking that is nobody's thing", n, w.keptThings())
		}
	})
}

// A kind of thing that the engine has never heard of needs its declaration and nothing else: a machine that is reserved for a while, whose
// provider numbers its reservations; a room for whole days; a visit whose time the provider assigns.
func TestTH5_AnUnrelatedKindOfThingNeedsOnlyItsDeclaration(t *testing.T) {
	when := map[string]any{"type": "string", "format": "local-date-time"}
	day := map[string]any{"type": "string", "format": "date"}
	name := map[string]any{"type": "string"}
	for _, c := range []struct {
		capability, statement, input, result string
		inputs                               map[string]any
		outputs                              []string
		makes                                taskplanner.Thing
		id, starts, ends, values             string
	}{
		{
			capability: "machine.reserve", statement: "Reserve press-2 from 06:00 to 08:00",
			inputs: map[string]any{"machine": name, "from": when, "until": when},
			input:  `{"machine":"press-2","from":"2030-06-15T06:00:00","until":"2030-06-15T08:00:00"}`,
			result: `{"state":"held","slot":4711,"hall":"B"}`, outputs: []string{"state", "slot", "hall"},
			makes: taskplanner.Thing{Type: "machine_slot", ID: "slot", Starts: []string{"from"}, Ends: []string{"until"}, Keeps: []string{"machine", "hall"}},
			id:    "4711", starts: "2030-06-15T04:00:00Z", ends: "2030-06-15T06:00:00Z", values: `{"hall":"B","machine":"press-2"}`,
		},
		{
			capability: "room.reserve", statement: "Reserve the room Seeblick from 2030-06-15 to 2030-06-17",
			inputs: map[string]any{"room": name, "arrival": day, "departure": day},
			input:  `{"room":"Seeblick","arrival":"2030-06-15","departure":"2030-06-17"}`,
			result: `{"state":"held","stay":"S-9"}`, outputs: []string{"state", "stay"},
			makes: taskplanner.Thing{Type: "stay", ID: "stay", Starts: []string{"arrival"}, Ends: []string{"departure"}, Keeps: []string{"room"}},
			id:    "S-9", starts: "2030-06-14T22:00:00Z", ends: "2030-06-16T22:00:00Z", values: `{"room":"Seeblick"}`,
		},
		{
			capability: "visit.request", statement: "Request a visit for the boiler",
			inputs: map[string]any{"device": name},
			input:  `{"device":"boiler"}`,
			result: `{"state":"held","visit":"V-3","from":"2030-06-18T08:00:00+02:00","to":"2030-06-18T12:00:00+02:00"}`, outputs: []string{"state", "visit", "from", "to"},
			makes: taskplanner.Thing{Type: "visit", ID: "visit", Starts: []string{"from"}, Ends: []string{"to"}, Keeps: []string{"device"}},
			id:    "V-3", starts: "2030-06-18T06:00:00Z", ends: "2030-06-18T10:00:00Z", values: `{"device":"boiler"}`,
		},
	} {
		t.Run(c.makes.Type, func(t *testing.T) {
			required := make([]any, 0, len(c.inputs))
			for in := range c.inputs {
				required = append(required, in)
			}
			catalog, err := taskplanner.NewRegistry(taskplanner.CapabilityDef{
				ID: c.capability, Version: "1", Description: "Does what its name says.", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, RetrySafe: true,
				InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": c.inputs},
				Outputs:     c.outputs, Outcome: &taskplanner.Outcome{Field: "state", Op: "equals", Value: json.RawMessage(`"held"`)}, Makes: &c.makes,
			})
			if err != nil {
				t.Fatal(err)
			}
			w := newWorld(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"`+c.statement+`"},"steps":[{"key":"it","capability":"`+c.capability+`","input":`+c.input+`}]}`)
			w.zone = "Europe/Berlin"
			w.interp.On(c.statement, InterpretWork)
			w.catalog = catalog
			w.providers = map[string]engine.Provider{c.capability: making("plant.example", c.result)}
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.ask(c.statement, "Done:")
			got := w.things(aliceHere)
			if len(got) != 1 {
				t.Fatalf("%d things, want 1: %+v", len(got), got)
			}
			g := got[0]
			values, _ := json.Marshal(g.Values)
			if g.Type != c.makes.Type || g.ExternalID != c.id || g.Source != "plant.example" || string(values) != c.values ||
				g.Starts.UTC().Format(time.RFC3339) != c.starts || g.Ends.UTC().Format(time.RFC3339) != c.ends {
				t.Errorf("the thing is %+v with %s", g, values)
			}
		})
	}
}
