//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// What a new step takes from the earlier thing that it is for (robotelos/robotelos#1055, plan 3.67): "and a taxi there" is a taxi to the restaurant
// on the day of the table. Code takes over the day and the place, offers the time, and books nothing before the person has seen them.

const (
	askLumen  = "Book a table for two at Bistro Lumen on Saturday at 19:00"
	lumenPlan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table at Bistro Lumen"},
	  "steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2,"restaurant_name":"Bistro Lumen"}}]}`
	askTaxiThere = "And a taxi there"
	// taxiThere is the plan of a request that names neither a day nor a time: both are the planner's placeholders.
	taxiThere = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi"},
	  "steps":[{"key":"taxi","capability":"taxi.book","input":{"date":"2030-01-01","time":"00:00"},"provenance":{
	    "date":{"source":"default","confidence":0,"quote":""},"time":{"source":"default","confidence":0,"quote":""}}}]}`
	// taxiNoDay leaves the day out altogether.
	taxiNoDay = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi"},
	  "steps":[{"key":"taxi","capability":"taxi.book","input":{"time":"00:00"},"provenance":{"time":{"source":"default","confidence":0,"quote":""}}}]}`
)

// taxiSundayPlan is a taxi on a day and to a place that the person named.
const taxiSundayPlan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi"},
	  "steps":[{"key":"taxi","capability":"taxi.book","input":{"date":"2030-06-16","time":"18:30","destination":"the harbour"},"provenance":{
	    "date":{"source":"user","confidence":1,"quote":"16 June 2030"},"time":{"source":"user","confidence":1,"quote":"18:30"}}}]}`

// thereWorld has a table at Bistro Lumen; the plans for the taxi follow it.
func thereWorld(t *testing.T, trust bool, plans ...string) *world {
	t.Helper()
	w := referWorld(t, 0, slices.Concat([]string{lumenPlan}, plans)...)
	w.trustReferences = trust
	w.interp.On(askLumen, InterpretWork).On(askTaxiThere, InterpretWork).On("yes, that time", InterpretValues("time", "19:00")).
		On("18:30", InterpretValues("time", "18:30")).On("go ahead", InterpretApprove)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askLumen, "Done:")
	w.eventually("the table to be kept", func() bool { return w.keptThings() == 1 })
	return w
}

// assumedIn is what the question offers for the field, "" when it offers nothing.
func assumedIn(t *testing.T, facts map[string]any, field string) string {
	t.Helper()
	raw, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Ask []struct {
			Field   string `json:"field"`
			Assumed string `json:"assumed"`
		} `json:"ask"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	for _, a := range data.Ask {
		if a.Field == field {
			return a.Assumed
		}
	}
	return ""
}

func (w *world) approvalOpen() bool {
	return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1 && w.approvalFacts() != nil
}

func (w *world) taxisSent() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'taxi.book'`)
}

// The day and the place are not asked again, the time is on offer, and the question for a yes shows all three. It holds as well when the
// planner leaves the day out, and for a capability that would not ask for a yes itself: the catalog of the scenarios books without one.
func TestTK1_ATaxiThereTakesTheDayAndThePlaceOfTheTable(t *testing.T) {
	for _, c := range []struct {
		name  string
		plans []string
	}{
		{"placeholders", []string{taxiThere}},
		{"no day", []string{taxiNoDay, taxiNoDay}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := thereWorld(t, true, c.plans...)
			w.model.Refer("1")
			talk := w.converse()
			talk.say(askTaxiThere, "Quick question")
			facts := w.askedFacts()
			if len(facts) != 1 || !slices.Equal(fieldsOf(facts[0]), []string{"time"}) || assumedIn(t, facts[0], "time") != "19:00" {
				t.Fatalf("the person was asked %+v, want only whether 19:00 is right", facts)
			}
			w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
			talk.say("yes, that time", "")
			w.eventually("the yes to be asked for", w.approvalOpen)
			if n := w.taxisSent(); n != 0 {
				t.Fatalf("%d taxis before the yes", n)
			}
			raw, _ := json.Marshal(w.approvalFacts())
			for _, v := range []string{"2030-06-15", "19:00", "Bistro Lumen"} {
				if !strings.Contains(string(raw), v) {
					t.Errorf("the question for a yes lacks %s: %s", v, raw)
				}
			}
			talk.say("go ahead", "Done:")
			w.wantRelations("T-1 for R-1 chosen")
		})
	}
}

// While the model's pick is not trusted, the person is asked whether the taxi is for the table and at what time, and not for the day.
func TestTK2_TheDayIsNotAskedWithTheThing(t *testing.T) {
	w := thereWorld(t, false, taxiThere, taxiThere)
	w.interp.On("yes, for the table", InterpretAnswer)
	w.model.Refer("1", "1")
	talk := w.converse()
	talk.say(askTaxiThere, "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	talk.say("yes, for the table", "Quick question")
	facts := w.askedFacts()
	if len(facts) != 2 || !slices.Equal(fieldsOf(facts[0]), []string{"for", "time"}) || !slices.Equal(fieldsOf(facts[1]), []string{"time"}) || assumedIn(t, facts[1], "time") != "19:00" {
		t.Fatalf("the person was asked %+v, want the thing and the time, then whether 19:00 is right", facts)
	}
	w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
	talk.say("18:30", "")
	w.eventually("the yes to be asked for", w.approvalOpen)
	talk.say("go ahead", "Done:")
	w.wantRelations("T-1 for R-1 confirmed")
	var sent struct{ Date, Time, Destination string }
	if err := json.Unmarshal([]byte(w.opInput("taxi")), &sent); err != nil || sent.Date != "2030-06-15" || sent.Time != "18:30" || sent.Destination != "Bistro Lumen" {
		t.Errorf("sent %+v (%v)", sent, err)
	}
}

// Without a thing that is meant nothing is taken over and nothing is offered: not when the words mean none, and not from a table of another
// person, who may well be in the same conversation, or of another agent.
func TestTK3_NothingIsTakenWithoutAThingOfThePerson(t *testing.T) {
	for _, c := range []struct{ name, change, pick string }{
		{"the words mean none", `SELECT 1`, "none"},
		{"a table of another person", `UPDATE robotelos_things SET owner_id = 'par_bob'`, "1"},
		{"a table of another agent", `UPDATE robotelos_things SET agent_id = 'waiter'`, "1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := thereWorld(t, true, taxiThere)
			w.model.Refer(c.pick)
			if _, err := w.admin.Exec(c.change); err != nil {
				t.Fatal(err)
			}
			w.converse().say(askTaxiThere, "Quick question")
			facts := w.askedFacts()
			if len(facts) != 1 || !slices.Equal(fieldsOf(facts[0]), []string{"date", "time"}) || assumedIn(t, facts[0], "time")+assumedIn(t, facts[0], "date") != "" {
				t.Errorf("the person was asked %+v, want the day and the time and nothing on offer", facts)
			}
			if raw, _ := json.Marshal(facts); strings.Contains(string(raw), "Lumen") {
				t.Errorf("the question shows the table: %s", raw)
			}
		})
	}
}

// What the person said themselves stays, also when the taxi is for the table.
func TestTK4_WhatThePersonSaidIsNotReplaced(t *testing.T) {
	const ask = "For the table: a taxi to the harbour on 16 June 2030 at 18:30"
	w := thereWorld(t, true, taxiSundayPlan)
	w.interp.On(ask, InterpretWork)
	w.model.Refer("1")
	w.ask(ask, "Done:")
	var sent struct{ Date, Time, Destination string }
	if err := json.Unmarshal([]byte(w.opInput("taxi")), &sent); err != nil || sent.Date != "2030-06-16" || sent.Time != "18:30" || sent.Destination != "the harbour" {
		t.Errorf("sent %+v (%v)", sent, err)
	}
	w.wantRelations("T-1 for R-1 chosen")
}
