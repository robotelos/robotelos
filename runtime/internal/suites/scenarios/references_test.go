//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// What a new thing is for (ADR 0059 slice 2, robotelos/robotelos#981, plan 3.59). The model picks from a numbered list that code made, never
// by an identifier. What it leaves open is asked, once, and nothing is stored that nobody picked.

const (
	askTableSunday = "Book a table for four on Sunday at 12:30"
	askTaxiTable   = "Book a taxi for 18:00 to the restaurant"
	askTaxiOpen    = "Book a taxi to the restaurant"
	sundayAnswer   = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table for four on Sunday"},
	  "steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-16","time":"12:30","party_size":4}}]}`
	taxiNoTime = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi to the restaurant"},
	  "steps":[{"key":"ride","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"},"provenance":{"time":{"source":"default","confidence":0,"quote":""}}}]}`
	taxiGuess = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi to the restaurant"},
	  "steps":[{"key":"ride","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"},"provenance":{"time":{"source":"inferred","confidence":0.4}}}]}`
)

// numbering is a provider that numbers what it makes: R-1, R-2 and so on, once for each idempotency key.
type numbering struct {
	*Restaurant
	source, prefix string
}

func (n numbering) Source() string { return n.source }

func (n numbering) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	if _, err := n.Restaurant.Invoke(ctx, c); err != nil {
		return nil, err
	}
	made, _ := n.Counts()
	return json.RawMessage(confirmed(fmt.Sprintf("%s-%d", n.prefix, made))), nil
}

// Lookup finds what was made under the number it was given.
func (n numbering) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	_, found, err := n.Restaurant.Lookup(ctx, c)
	made, _ := n.Counts()
	return json.RawMessage(confirmed(fmt.Sprintf("%s-%d", n.prefix, made))), found, err
}

// referWorld has as many tables as asked for: R-1 for two on Saturday evening, R-2 for four on Sunday noon. The plans follow them.
func referWorld(t *testing.T, tables int, plans ...string) *world {
	t.Helper()
	w := newWorld(t, slices.Concat([]string{ReserveAnswer, sundayAnswer}[:tables], plans)...)
	w.interp.On(askTableSunday, InterpretWork).On(askTaxiTable, InterpretWork).On(askTaxiOpen, InterpretWork)
	w.providers = map[string]engine.Provider{
		capabilities.RestaurantReserve: numbering{&Restaurant{}, "bistro.example", "R"},
		capabilities.TaxiBook:          numbering{&Restaurant{}, "taxi.example", "T"},
	}
	return w
}

func (w *world) bookTables(n int) {
	w.t.Helper()
	w.start(w.engine("engine-1", engine.Hooks{}))
	for _, ask := range []string{askTableAt, askTableSunday}[:n] {
		w.ask(ask, "Done:")
	}
	w.eventually("the tables to be kept", func() bool { return w.keptThings() == n })
}

// relations are the relations of alice's things, by what the providers call them.
func (w *world) relations() []string {
	w.t.Helper()
	db := pgtest.OpenDB(w.t, w.sch.Engine, 2)
	links, err := engine.ThingLinks(w.ctx, db, aliceHere)
	if err != nil {
		w.t.Fatal(err)
	}
	name := map[string]string{}
	for _, x := range w.things(aliceHere) {
		name[x.ID] = x.ExternalID
	}
	out := make([]string, 0, len(links))
	for _, l := range links {
		out = append(out, name[l.From]+" "+l.Relation+" "+name[l.To]+" "+l.Basis)
	}
	return out
}

func (w *world) wantRelations(want ...string) {
	w.t.Helper()
	if got := w.relations(); !slices.Equal(got, want) {
		w.t.Errorf("relations %q, want %q", got, want)
	}
}

// referAsked is the question to the model with that index, as the model reads it.
func (w *world) referAsked(i int) (taskplanner.ReferInput, string) {
	w.t.Helper()
	all := w.model.ReferRequests()
	if len(all) <= i {
		w.t.Fatalf("the model was asked %d times which thing is meant, want more than %d", len(all), i)
	}
	var call struct {
		Input taskplanner.ReferInput `json:"input"`
	}
	if err := json.Unmarshal(all[i].Input, &call); err != nil {
		w.t.Fatal(err)
	}
	_, user, err := taskplanner.RenderRefer(call.Input)
	if err != nil {
		w.t.Fatal(err)
	}
	return call.Input, user
}

// offeredThings are the things that the person was asked to choose from in their last question, by their day.
func (w *world) offeredThings() []string {
	w.t.Helper()
	facts := w.askedFacts()
	if len(facts) == 0 {
		w.t.Fatal("the person was asked nothing")
	}
	raw, _ := json.Marshal(facts[len(facts)-1])
	if strings.Contains(string(raw), "thing_") || strings.Contains(string(raw), "R-1") {
		w.t.Errorf("the question names an identifier: %s", raw)
	}
	var data struct {
		Ask []struct {
			Reason  string                    `json:"reason"`
			Options []taskplanner.ListedThing `json:"options"`
		} `json:"ask"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, a := range data.Ask {
		if a.Reason == taskplanner.AskWhich {
			for _, o := range a.Options {
				out = append(out, o.Starts)
			}
		}
	}
	return out
}

func TestTR1_ATaxiToTheDinnerIsForTheTable(t *testing.T) {
	w := referWorld(t, 1, taxiPlan)
	w.trustReferences = true
	w.model.Refer("1")
	w.bookTables(1)
	w.ask(askTaxiTable, "Done:")
	w.wantRelations("T-1 for R-1 chosen")
	in, user := w.referAsked(0)
	if len(in.Things) != 1 || in.Things[0].Type != "reservation" || in.Things[0].Starts != "2030-06-15T19:00" || in.More {
		t.Errorf("the list is %+v", in)
	}
	if strings.Contains(user, "thing_") || strings.Contains(user, "R-1") {
		t.Errorf("the model is shown an identifier:\n%s", user)
	}
	if n := w.waits("OPEN") + w.waits("RESOLVED"); n != 0 {
		t.Errorf("%d questions, want none", n)
	}
}

// As long as the model is not trusted, its pick is a question. The person's yes is what the relation rests on, and a no leaves none.
func TestTR2_APickIsConfirmedWhileTheModelIsNotTrusted(t *testing.T) {
	for _, c := range []struct {
		answer, second string
		want           []string
	}{
		{"yes, that one", "1", []string{"T-1 for R-1 confirmed"}},
		{"no", "none", nil},
	} {
		t.Run(c.answer, func(t *testing.T) {
			w := referWorld(t, 1, taxiPlan, taxiPlan)
			w.model.Refer("1", c.second)
			w.interp.On(c.answer, InterpretAnswer)
			w.bookTables(1)
			talk := w.converse()
			talk.say(askTaxiTable, "Quick question")
			if got := w.offeredThings(); !slices.Equal(got, []string{"2030-06-15T19:00"}) {
				t.Errorf("the person was offered %q", got)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'taxi.book'`); n != 0 {
				t.Fatalf("%d taxis before the answer", n)
			}
			w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
			talk.say(c.answer, "Done:")
			w.wantRelations(c.want...)
			if in, user := w.referAsked(1); !slices.Equal(in.Offered, []int{1}) || !strings.Contains(user, "<asked>") || !strings.Contains(in.Request, c.answer) {
				t.Errorf("the answer was read with %+v", in)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'taxi.book'`); n != 1 {
				t.Errorf("%d taxis, want 1", n)
			}
		})
	}
}

func TestTR3_OfTwoTablesThePersonSaysWhich(t *testing.T) {
	for _, trust := range []bool{false, true} {
		t.Run(fmt.Sprintf("trust %v", trust), func(t *testing.T) {
			const answer = "the one on Saturday"
			w := referWorld(t, 2, taxiPlan, taxiPlan)
			w.trustReferences = trust
			w.model.Refer("unclear", "1")
			w.interp.On(answer, InterpretAnswer)
			w.bookTables(2)
			talk := w.converse()
			talk.say(askTaxiTable, "Quick question")
			if got := w.offeredThings(); !slices.Equal(got, []string{"2030-06-15T19:00", "2030-06-16T12:30"}) { // as they take place
				t.Errorf("the person was offered %q", got)
			}
			w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
			w.wantRelations()
			talk.say(answer, "Done:")
			w.wantRelations("T-1 for R-1 confirmed")
		})
	}
}

// Only what the person's agent made for them, what is not over and what still stands is on the list. Without a list the model is not asked.
func TestTR4_WithoutAFittingThingTheTaxiIsJustATaxi(t *testing.T) {
	for _, c := range []struct{ name, change string }{
		{"a table that is over", `UPDATE robotelos_things SET starts_at = now() - interval '1 hour'`},
		{"a table of another agent", `UPDATE robotelos_things SET agent_id = 'waiter'`},
		{"a table of another person", `UPDATE robotelos_things SET owner_id = 'par_bob'`},
		{"a table that was cancelled", `UPDATE robotelos_goal_effects SET undone_at = now(), successor_run_id = 'run_x'`},
		{"another kind of thing", `UPDATE robotelos_things SET type = 'parcel'`},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := referWorld(t, 1, taxiPlan)
			w.trustReferences = true
			w.model.Refer("1")
			w.bookTables(1)
			w.eventually("the effect to be kept", func() bool { return w.count(`SELECT count(*) FROM robotelos_goal_effects`) == 1 })
			if _, err := w.admin.Exec(c.change); err != nil {
				t.Fatal(err)
			}
			w.ask(askTaxiTable, "Done:")
			if n := len(w.model.ReferRequests()); n != 0 {
				t.Errorf("the model was asked %d times", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_thing_links`); n != 0 {
				t.Errorf("%d relations, want none", n)
			}
		})
	}
	t.Run("the words mean none of them", func(t *testing.T) {
		w := referWorld(t, 1, taxiPlan)
		w.model.Refer("none")
		w.bookTables(1)
		w.ask(askTaxiTable, "Done:")
		w.wantRelations()
		if n := len(w.askedFacts()); n != 0 {
			t.Errorf("the person was asked %d times", n)
		}
	})
}

// A number that is not on the list stores nothing: the person is asked, and asked once. When it is still open then, the taxi goes ahead.
func TestTR5_ANumberThatIsNotOnTheListIsRefused(t *testing.T) {
	w := referWorld(t, 1, taxiPlan, taxiPlan)
	w.trustReferences = true
	w.model.Refer("7", "0")
	w.interp.On("hm", InterpretAnswer)
	w.bookTables(1)
	talk := w.converse()
	talk.say(askTaxiTable, "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	w.wantRelations()
	talk.say("hm", "Done:")
	w.wantRelations()
	if n := len(w.askedFacts()); n != 1 {
		t.Errorf("the person was asked %d times, want once", n)
	}
}

// A value that is missing and the thing that is meant are one question.
func TestTR6_WhatIsMissingAndWhatItIsForAreAskedTogether(t *testing.T) {
	w := referWorld(t, 1, taxiNoTime, taxiPlan)
	w.model.Refer("1", "1")
	w.interp.On("at 18:00, and yes", InterpretAnswer)
	w.bookTables(1)
	talk := w.converse()
	talk.say(askTaxiOpen, "Quick question")
	facts := w.askedFacts()
	if len(facts) != 1 || !slices.Equal(fieldsOf(facts[0]), []string{"for", "time"}) {
		t.Fatalf("the person was asked %+v, want the time and the thing at once", facts)
	}
	if in, _ := w.referAsked(0); strings.Contains(string(in.Input), "time") {
		t.Errorf("the model is shown a time that nobody gave: %s", in.Input)
	}
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	talk.say("at 18:00, and yes", "Done:") // the step is named anew: ride, then taxi
	w.wantRelations("T-1 for R-1 confirmed")
}

// A guess is not asked together with the thing: a yes would be the answer to both, and the time would still be a guess in the new plan.
func TestTR8_AGuessIsAskedAfterTheThing(t *testing.T) {
	w := referWorld(t, 1, taxiGuess, taxiGuess)
	w.model.Refer("1", "1")
	w.interp.On("yes, the table", InterpretAnswer).On("half past six is right", InterpretValues("time", "18:30"))
	w.bookTables(1)
	talk := w.converse()
	talk.say(askTaxiOpen, "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	talk.say("yes, the table", "Quick question")
	facts := w.askedFacts()
	if len(facts) != 2 || !slices.Equal(fieldsOf(facts[0]), []string{"for"}) || !slices.Equal(fieldsOf(facts[1]), []string{"time"}) {
		t.Fatalf("the person was asked %+v, want the thing and then the time", facts)
	}
	w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
	talk.say("half past six is right", "Done:")
	w.wantRelations("T-1 for R-1 confirmed")
}

const askMachineSlot, askCleaning = "Reserve press-2 from 06:00 to 08:00", "Order a cleaning at 08:00 after the press run"

// machineWorld offers a machine that can be reserved and a cleaning that can be for it, and nothing else.
func machineWorld(t *testing.T) *world {
	t.Helper()
	when, name := map[string]any{"type": "string", "format": "local-date-time"}, map[string]any{"type": "string"}
	def := func(id string, inputs map[string]any, makes taskplanner.Thing, refers *taskplanner.Reference) taskplanner.CapabilityDef {
		var required []any
		for in := range inputs {
			required = append(required, in)
		}
		return taskplanner.CapabilityDef{
			ID: id, Version: "1", Description: "Does what its name says.", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": inputs},
			Outputs:     []string{"status", "reservation_id"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
			Makes: &makes, Refers: refers,
		}
	}
	catalog, err := taskplanner.NewRegistry(
		def("machine.reserve", map[string]any{"machine": name, "from": when, "until": when},
			taskplanner.Thing{Type: "machine_slot", ID: "reservation_id", Starts: []string{"from"}, Ends: []string{"until"}, Keeps: []string{"machine"}}, nil),
		def("cleaning.order", map[string]any{"at": when},
			taskplanner.Thing{Type: "cleaning", ID: "reservation_id", Starts: []string{"at"}},
			&taskplanner.Reference{Relation: taskplanner.RelationFor, Types: []string{"machine_slot"}}),
	)
	if err != nil {
		t.Fatal(err)
	}
	w := newWorld(t,
		`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"`+askMachineSlot+`"},"steps":[{"key":"it","capability":"machine.reserve","input":{"machine":"press-2","from":"2030-06-15T06:00:00","until":"2030-06-15T08:00:00"}}]}`,
		`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"`+askCleaning+`"},"steps":[{"key":"it","capability":"cleaning.order","input":{"at":"2030-06-15T08:00:00"}}]}`)
	w.interp.On(askMachineSlot, InterpretWork).On(askCleaning, InterpretWork)
	w.catalog, w.trustReferences, w.zone = catalog, true, "Europe/Berlin"
	w.model.Refer("1")
	w.providers = map[string]engine.Provider{
		"machine.reserve": numbering{&Restaurant{}, "plant.example", "M"}, "cleaning.order": numbering{&Restaurant{}, "clean.example", "C"},
	}
	return w
}

// The engine knows no kind of thing: a cleaning is for a reserved machine because their declarations say so.
func TestTR7_AnUnrelatedDomainNeedsOnlyItsDeclaration(t *testing.T) {
	w := machineWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askMachineSlot, "Done:")
	w.ask(askCleaning, "Done:")
	w.wantRelations("C-1 for M-1 chosen")
	if in, _ := w.referAsked(0); len(in.Things) != 1 || in.Things[0].Starts != "2030-06-15T06:00" || in.Things[0].Ends != "2030-06-15T08:00" {
		t.Errorf("the list is %+v, want the times of the zone", in.Things)
	}
}

const askBothTaxis = "Book a taxi for 18:00 to the restaurant and one for 23:00 to the main station"

const twoTaxis = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book two taxis"},"steps":[
  {"key":"%s","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:00","destination":"Bistro Lumen"}},
  {"key":"%s","capability":"taxi.book","input":{"date":"2030-06-15","time":"23:00","destination":"Main station"}}]}`

// A yes is about the taxi that was asked about, and about no other of the same request. When the new plan names both anew, nobody can say
// which is which: nothing is stored, and the person is not asked again.
func TestTR9_AYesIsAboutTheStepThatWasAskedAbout(t *testing.T) {
	for _, c := range []struct {
		name, first, second, there, home string
		asked                            int
		want                             string // where the rides with a relation go, and its basis
	}{
		{"the same names", "1", "none", "taxi", "taxi_home", 3, `"Bistro Lumen" confirmed`},
		{"both named anew", "1", "1", "ride", "ride_home", 2, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := referWorld(t, 1, fmt.Sprintf(twoTaxis, "taxi", "taxi_home"), fmt.Sprintf(twoTaxis, c.there, c.home))
			w.model.Refer(c.first, c.second, "1")
			w.interp.On("yes", InterpretAnswer).On(askBothTaxis, InterpretWork)
			w.bookTables(1)
			talk := w.converse()
			talk.say(askBothTaxis, "Quick question")
			w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
			talk.say("yes", "Done:")
			if got := w.str(`SELECT string_agg(f.value::text || ' ' || l.basis, ', ') FROM robotelos_thing_links l
				JOIN robotelos_facts f ON f.scope_kind = 'resource' AND f.scope_id = l.from_thing_id AND f.key = 'destination'`); got != c.want {
				t.Errorf("rides with a relation: %q, want %q", got, c.want)
			}
			if n, q := len(w.model.ReferRequests()), len(w.askedFacts()); n != c.asked || q != 1 {
				t.Errorf("the model was asked %d times and the person %d times, want %d and once", n, q, c.asked)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_things WHERE type = 'ride'`); n != 2 {
				t.Errorf("%d rides, want 2", n)
			}
		})
	}
}

// The taxi does not wait for a question that fails: it is booked without a relation.
func TestTR10_AQuestionThatFailsDoesNotStopTheTaxi(t *testing.T) {
	w := referWorld(t, 1, taxiPlan)
	w.trustReferences = true
	w.model.Refer(ReferFails)
	w.bookTables(1)
	w.ask(askTaxiTable, "Done:")
	w.wantRelations()
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = 'refer/taxi' AND state = 'FAILED'`); n != 1 {
		t.Errorf("%d failed questions, want 1: the test would prove nothing", n)
	}
}

// The question which thing is meant takes nothing from how often the person may be asked for values.
func TestTR11_AfterTheThingTheValuesAreStillAsked(t *testing.T) {
	w := referWorld(t, 1, AskForTime, taxiGuess, taxiGuess)
	w.model.Refer("1", "1")
	w.interp.On("in the evening", InterpretAnswer).On("yes, the table", InterpretAnswer).On("half past six is right", InterpretValues("time", "18:30"))
	w.bookTables(1)
	talk := w.converse()
	for i, say := range []string{askTaxiOpen, "in the evening"} {
		talk.say(say, "Quick question")
		w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 && w.waits("RESOLVED") == i })
	}
	talk.say("yes, the table", "Quick question")
	w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
	talk.say("half past six is right", "Done:")
	w.wantRelations("T-1 for R-1 confirmed")
}

// crashOnTaxi stops the engine after the first taxi was sent and before its result is recorded.
func crashOnTaxi() engine.Hooks {
	return engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "c/") && strings.HasSuffix(key, "/taxi") {
			return engine.ErrCrash
		}
		return nil
	}}
}

// The answer of the model is kept: an engine that takes over asks nothing again and stores the same relation.
func TestTR12_ThePickSurvivesACrash(t *testing.T) {
	w := referWorld(t, 1, taxiPlan)
	w.trustReferences = true
	w.model.Refer("1", "none")
	crashed := w.start(w.engine("engine-A", crashOnTaxi()))
	w.ask(askTableAt, "Done:")
	said := make(chan []string, 1)
	go func() { said <- w.ask(askTaxiTable, "Done:") }()
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	<-said
	w.wantRelations("T-1 for R-1 chosen")
	if n := len(w.model.ReferRequests()); n != 1 {
		t.Errorf("the model was asked %d times, want once", n)
	}
}

// Between the pick and the booking time may pass, here for an approval. What is not true any more is not stored.
func TestTR13_WhatChangedBeforeTheBookingLeavesNoRelation(t *testing.T) {
	for _, c := range []struct {
		name, change string
		want         []string
	}{
		{"nothing changed", `SELECT 1`, []string{"T-1 for R-1 chosen"}},
		{"the table was cancelled", `UPDATE robotelos_goal_effects SET undone_at = now(), successor_run_id = 'run_x'`, nil},
		{"the step was another one when it was asked about", `UPDATE robotelos_engine_operations SET input = replace(input::text, 'Bistro Lumen', 'Harbour')::json WHERE op_key = 'refer/taxi'`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := referWorld(t, 1, taxiPlan)
			w.catalog, w.trustReferences = withApproval(t), true
			w.model.Refer("1")
			w.interp.On("go ahead", InterpretApprove)
			w.bookTables(1)
			w.eventually("the effect to be kept", func() bool { return w.count(`SELECT count(*) FROM robotelos_goal_effects`) == 1 })
			talk := w.converse()
			if err := talk.conv.Send(w.ctx, askTaxiTable); err != nil {
				t.Fatal(err)
			}
			w.eventually("the approval to be asked", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1 &&
					w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/approval/%' AND state = 'SUCCEEDED'`) == 1
			})
			if _, err := w.admin.Exec(c.change); err != nil {
				t.Fatal(err)
			}
			talk.say("go ahead", "Done:")
			w.wantRelations(c.want...)
		})
	}
}
