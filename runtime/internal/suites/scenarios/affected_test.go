//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	robotelos "github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// What was made for a thing is brought up when the thing goes (ADR 0059 slice 3, robotelos/robotelos#982, plan 3.61). Code follows the
// relations, the person gets one message, and nothing that rests on the thing is changed.

const (
	askTaxiHome = "Book a taxi for 23:00 to the main station"
	taxiHome    = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi at 23:00"},
	  "steps":[{"key":"taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"23:00","destination":"Main station"}}]}`
)

// tableEvening has a table, a taxi to it, a reminder for that taxi, and a taxi home that is for nothing, each asked for in a conversation of its own. What
// would cancel a taxi or a reminder is there too, and was sent nothing. The plans follow.
func tableEvening(t *testing.T, plans ...string) (*world, []*ender) {
	t.Helper()
	w := newWorld(t, slices.Concat([]string{ReserveAnswer, taxiPlan, remindPlan, taxiHome}, plans)...)
	w.trustReferences, w.catalog = true, RestaurantCatalog()
	remind, _ := capabilities.Registry().Lookup(capabilities.ReminderCreate)
	w.catalog.(Catalog)[remind.ID] = remind
	reminders, err := capabilities.NewReminders(pgtest.OpenDB(t, w.sch.Engine, 2), "UTC")
	if err != nil {
		t.Fatal(err)
	}
	w.providers = map[string]engine.Provider{
		capabilities.RestaurantReserve: numbering{&Restaurant{}, "bistro.example", "R"},
		capabilities.TaxiBook:          numbering{&Restaurant{}, "taxi.example", "T"},
		capabilities.ReminderCreate:    reminders,
	}
	var enders []*ender
	for _, c := range []struct{ kind, source string }{{capabilities.ThingReservation, "bistro.example"}, {capabilities.ThingRide, "taxi.example"}, {capabilities.ThingReminder, "robotelos"}} {
		def, _ := capabilities.RegistryWithTest().Lookup(capabilities.RestaurantCancel)
		if c.kind != capabilities.ThingReservation {
			def.ID, def.Ends = c.kind+".cancel", &taskplanner.Ending{Type: c.kind, Input: def.Ends.Input}
		}
		e := &ender{source: c.source, result: `{"status":"cancelled","reservation_id":"X"}`}
		w.catalog.(Catalog)[def.ID], w.providers[def.ID] = def, e
		enders = append(enders, e)
	}
	w.interp.On(askTaxiTable, InterpretWork).On(askRemind, InterpretWork).On(askTaxiHome, InterpretWork).On(askNoDinner, InterpretWork)
	w.model.Refer("1", "1", "none", "1")
	w.start(w.engine("engine-1", engine.Hooks{}))
	for i, ask := range []string{askTableAt, askTaxiTable, askRemind, askTaxiHome} {
		w.ask(ask, "Done:")
		w.eventually("the thing to be kept", func() bool { return w.keptThings() == i+1 })
	}
	w.eventually("the effects to be kept", func() bool { return w.count(`SELECT count(*) FROM robotelos_goal_effects`) == 3 })
	return w, enders
}

// concerned is what the facts told to the narrator name as made for the thing, by type and time, one entry for each message that names any.
// The facts name no identifier.
func (w *world) concerned() []string {
	w.t.Helper()
	var out []string
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Data["made_for_it"] == nil && f.Data["made_for_it_private"] == nil {
				continue
			}
			raw, _ := json.Marshal(f.Data)
			for _, id := range []string{"thing_", "R-1", "T-1", "rem_", "M-1", "V-1"} {
				if strings.Contains(string(raw), id) {
					w.t.Errorf("a message names an identifier: %s", raw)
				}
			}
			var data struct {
				Thing   *taskplanner.ListedThing  `json:"undone_thing"`
				Made    []taskplanner.ListedThing `json:"made_for_it"`
				More    bool                      `json:"made_for_it_more"`
				Private int                       `json:"made_for_it_private"`
			}
			if err := json.Unmarshal(raw, &data); err != nil {
				w.t.Fatal(err)
			}
			var parts []string
			if data.Thing != nil {
				parts = append(parts, data.Thing.Type+" "+data.Thing.Starts+" gone:")
			}
			for _, m := range data.Made {
				parts = append(parts, m.Type+" "+m.Starts)
			}
			if data.More {
				parts = append(parts, "more")
			}
			if data.Private > 0 {
				parts = append(parts, fmt.Sprintf("%d private", data.Private))
			}
			out = append(out, strings.Join(parts, " "))
		}
	}
	return out
}

func (w *world) wantConcerned(want ...string) {
	w.t.Helper()
	if got := w.concerned(); !slices.Equal(got, want) {
		w.t.Errorf("the messages name %q, want %q", got, want)
	}
}

// goes reports that the thing of the key is gone and waits until the person is asked.
func (w *world) goes(key string) {
	w.t.Helper()
	if got := w.observe(cancelled(key, 1)); got.Followed != 1 {
		w.t.Fatalf("the report: %+v, want one successor", got)
	}
	w.eventually("the person to be asked", func() bool { return w.saidTimes(nil, "no longer stands") == 1 })
}

const eveningGone = "reservation 2030-06-15T19:00 gone: reminder 2030-06-15T17:00 ride 2030-06-15T18:00"

// One message names the table, the ride and the reminder, and not the ride home. The same report again, and a newer one, tell nothing more.
// Whatever the person answers, or when they do not answer, the ride and the reminder stay.
func TestTC1_OneMessageNamesWhatWasMadeForTheTable(t *testing.T) {
	for _, answer := range []string{"APPROVE", "REJECT", ""} {
		t.Run("answer "+answer, func(t *testing.T) {
			w, enders := tableEvening(t, ReserveAnswer)
			w.goes("booking/R-1")
			w.wantConcerned(eveningGone)
			for _, v := range []int64{1, 2} {
				if got := w.observe(cancelled("booking/R-1", v)); got.Followed != 0 {
					t.Errorf("report %d again: %+v", v, got)
				}
			}
			if answer != "" {
				w.decideOpen(answer, "evt_again")
			} else {
				w.exec(`UPDATE robotelos_engine_waits SET expires_at = now() WHERE kind = 'APPROVAL' AND status = 'OPEN'`)
				w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE request->>'follows' IS NOT NULL AND status = 'RUNNING'`)
			}
			w.eventually("the successor to end", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->>'follows' IS NOT NULL AND status <> 'RUNNING'`) == 1
			})
			want := []string{eveningGone}
			if answer == "REJECT" { // the person does not want the evening: they are asked about the ride, which names its reminder (wentwith_test.go)
				want = append(want, "reminder 2030-06-15T17:00")
				w.asksToCancel("2030-06-15T18:00", 2)
			}
			w.wantConcerned(want...)
			if n := w.saidTimes(nil, "Made for it: reminder at 2030-06-15T17:00, ride at 2030-06-15T18:00"); n != 1 {
				t.Errorf("the person was told %d times, want once", n)
			}
			for _, e := range enders {
				e.wantSent(t)
			}
			w.wantRelations("T-1 for R-1 chosen", w.str(`SELECT external_id FROM robotelos_things WHERE type = 'reminder'`)+" for T-1 chosen")
		})
	}
}

// What no longer matters is not named: a ride that is over, one that was cancelled by its provider, one that the person cancelled. What rests on
// it is, and what is further away than the query follows is said to exist.
func TestTC2_OnlyWhatStillMattersIsNamed(t *testing.T) {
	const reminderOnly = "reservation 2030-06-15T19:00 gone: reminder 2030-06-15T17:00"
	// link says that the first thing is for the second, by their identifiers.
	link := func(w *world, from, to string) {
		w.exec(`INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key)
			SELECT f.account_id, f.owner_id, f.thing_id, 'for', t.thing_id, 'chosen', 'run_x', 'c/x' FROM robotelos_things f, robotelos_things t
			 WHERE f.external_id = $1 AND t.external_id = $2 AND f.type <> 'reservation'`, from, to)
	}
	another := func(w *world, id, at string) {
		w.exec(`INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, source, type, external_id, starts_at, run_id, op_key)
			SELECT 'thing_' || md5($1), account_id, owner_id, agent_id, source, 'ride', $1, $2::timestamptz, run_id, op_key FROM robotelos_things WHERE external_id = 'T-1'`, id, at)
	}
	for _, c := range []struct {
		name, want string
		change     func(*world)
	}{
		{"a ride that is over", reminderOnly, func(w *world) {
			w.exec(`UPDATE robotelos_things SET starts_at = now() - interval '1 hour' WHERE external_id = 'T-1'`)
		}},
		{"a ride that its provider cancelled", reminderOnly, func(w *world) {
			w.exec(`UPDATE robotelos_goal_effects SET undone_at = now(), successor_run_id = 'run_x' WHERE key = 'taxi/T-1'`)
		}},
		{"a relation that was ended", "reservation 2030-06-15T19:00 gone: ride 2030-06-15T18:00", func(w *world) {
			w.exec(`UPDATE robotelos_thing_links SET ended_at = now() WHERE to_thing_id = (SELECT thing_id FROM robotelos_things WHERE external_id = 'T-1')`)
		}},
		{"a ride of another agent", reminderOnly, func(w *world) {
			w.exec(`UPDATE robotelos_things SET agent_id = 'waiter' WHERE external_id = 'T-1'`)
		}},
		{"relations that form a cycle", eveningGone + " ride 2030-06-15T23:00", func(w *world) {
			link(w, "T-2", "T-1")
			link(w, "T-1", "T-2")
			w.exec(`INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key)
				SELECT account_id, owner_id, to_thing_id, 'for', from_thing_id, basis, run_id, op_key FROM robotelos_thing_links
				 WHERE to_thing_id = (SELECT thing_id FROM robotelos_things WHERE external_id = 'R-1')`)
		}},
		{"what rests on a ride that is over", reminderOnly + " ride 2030-06-15T23:00", func(w *world) {
			link(w, "T-2", "T-1")
			w.exec(`UPDATE robotelos_things SET starts_at = now() - interval '1 hour' WHERE external_id = 'T-1'`)
		}},
		{"a chain that is too long", eveningGone + " ride 2030-06-15T23:00 ride 2030-06-16T01:00 more", func(w *world) {
			another(w, "T-3", "2030-06-16T01:00:00Z")
			another(w, "T-4", "2030-06-16T02:00:00Z")
			link(w, "T-2", "T-1")
			link(w, "T-3", "T-2")
			link(w, "T-4", "T-3")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, _ := tableEvening(t, ReserveAnswer)
			c.change(w)
			w.goes("booking/R-1")
			w.wantConcerned(c.want)
		})
	}
	// A message has a limit of length, and one that names too much would never be posted.
	t.Run("more than can be named", func(t *testing.T) {
		w, _ := tableEvening(t, ReserveAnswer)
		for i := range 55 {
			id := fmt.Sprintf("X-%d", i)
			another(w, id, "2030-06-15T20:00:00Z")
			link(w, id, "R-1")
		}
		w.goes("booking/R-1")
		if got := w.concerned(); len(got) != 1 || strings.Count(got[0], "2030-06-15T")-1 != taskplanner.MaxListedThings || !strings.HasSuffix(got[0], " more") {
			t.Errorf("the message names %q, want %d and that there are more", got, taskplanner.MaxListedThings)
		}
	})
}

// The successor cannot be planned, so it asks for no yes. The message that says so is the one that names them.
func TestTC3_AMessageThatIsNoQuestionNamesThemToo(t *testing.T) {
	w, _ := tableEvening(t)
	w.policy.Deny(capabilities.RestaurantReserve)
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v", got)
	}
	w.eventually("the person to be told", func() bool { return w.saidTimes(nil, "The other side cancelled") == 1 })
	w.asksToCancel("2030-06-15T18:00", 1) // the table cannot be had again, so the ride is asked about, and that names its reminder
	w.wantConcerned(eveningGone, "reminder 2030-06-15T17:00")
}

// Two goals hold the same table, so two successors start. What was made for it is brought up by one of them.
func TestTC4_TwoGoalsOfOneTableNameThemOnce(t *testing.T) {
	w, _ := tableEvening(t, ReserveAnswer)
	w.exec(`INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision)
		SELECT 'goal_also', account_id, conversation_id, objective, criteria, 'ACHIEVED', 3, 1 FROM robotelos_goals WHERE goal_id = (SELECT goal_id FROM robotelos_goal_effects WHERE key = 'booking/R-1')`)
	w.exec(`INSERT INTO robotelos_goal_effects (account_id, key, goal_id, run_id, capability, valid_until, undone_when, thing_id)
		SELECT account_id, key, 'goal_also', run_id, capability, valid_until, undone_when, thing_id FROM robotelos_goal_effects WHERE key = 'booking/R-1'`)
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 2 {
		t.Fatalf("the report: %+v, want two successors", got)
	}
	w.eventually("both to ask", func() bool { return w.saidTimes(nil, "no longer stands") == 2 })
	w.wantConcerned(eveningGone)
}

// The table was booked in a group. The taxi and the reminder were asked for elsewhere, so in the group they are counted and not named.
func TestTC5_WhereOthersReadAlongTheyAreCounted(t *testing.T) {
	w, _ := tableEvening(t, ReserveAnswer)
	group, err := w.client.StartGroup(w.ctx, "Friends", "concierge")
	if err != nil {
		t.Fatal(err)
	}
	if err := group.Invite(w.ctx, bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, group.ID()); err != nil {
		t.Fatal(err)
	}
	var agent string
	for _, p := range group.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	if err := group.Send(w.ctx, askTableAt, robotelos.Mention(agent)); err != nil {
		t.Fatal(err)
	}
	w.eventually("the table of the group", func() bool { return w.keptAndAchieved("booking/R-2") })
	w.exec(`UPDATE robotelos_thing_links SET ended_at = now()`)
	w.exec(`INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key)
		SELECT f.account_id, f.owner_id, f.thing_id, 'for', t.thing_id, 'chosen', 'run_x', 'c/x' FROM robotelos_things f, robotelos_things t
		 WHERE (f.external_id = 'T-1' OR f.type = 'reminder') AND t.external_id = 'R-2'`)
	w.goes("booking/R-2")
	w.wantConcerned("reservation 2030-06-15T19:00 gone: 2 private")
}

// The person calls the dinner off themselves: the question names what was made for it, before the yes. When the restaurant then reports the
// table as cancelled, that is no news: nobody asks whether to book it again.
func TestTC6_TheirOwnCancellationNamesThemBeforeTheYes(t *testing.T) {
	w, enders := tableEvening(t, planNoDinner)
	c := w.converse()
	c.say(askNoDinner, "yes or no")
	w.wantConcerned("reminder 2030-06-15T17:00 ride 2030-06-15T18:00")
	w.decideOpen("APPROVE", "evt_yes")
	c.hear("Done:")
	enders[0].wantSent(t, `{"reservation_id":"R-1"}`)
	enders[1].wantSent(t)
	enders[2].wantSent(t)
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 0 {
		t.Errorf("the report of what the person did: %+v, want nothing started", got)
	}
	w.wantConcerned("reminder 2030-06-15T17:00 ride 2030-06-15T18:00")
}

// A machine reservation with the visit of a technician: other types, other members, and no change to the engine.
func TestTC7_AMachineAndTheVisitForItNeedOnlyTheirDeclarations(t *testing.T) {
	when, name := map[string]any{"type": "string", "format": "local-date-time"}, map[string]any{"type": "string"}
	object := func(props map[string]any, required ...any) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
	}
	held := &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)}
	catalog, err := taskplanner.NewRegistry(
		taskplanner.CapabilityDef{
			ID: "machine.reserve", Version: "1", Description: "Reserves a machine.", Kind: taskplanner.KindAction, RetrySafe: true, Approval: taskplanner.AskUnattended,
			InputSchema: object(map[string]any{"machine": name, "from": when, "until": when}, "machine", "from", "until"),
			Outputs:     []string{"status", "reservation_id"}, Outcome: held,
			Makes:   &taskplanner.Thing{Type: "machine_slot", ID: "reservation_id", Starts: []string{"from"}, Ends: []string{"until"}, Keeps: []string{"machine"}},
			Lasting: &taskplanner.Lasting{Key: "slot/{reservation_id}", Until: []string{"from"}, Undone: taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)}},
		},
		taskplanner.CapabilityDef{
			ID: "visit.request", Version: "1", Description: "Requests the visit of a technician.", Kind: taskplanner.KindAction, RetrySafe: true, Approval: taskplanner.AskUnattended,
			InputSchema: object(map[string]any{"at": when}, "at"),
			Outputs:     []string{"status", "reservation_id"}, Outcome: held,
			Makes:  &taskplanner.Thing{Type: "visit", ID: "reservation_id", Starts: []string{"at"}},
			Refers: &taskplanner.Reference{Relation: taskplanner.RelationFor, Types: []string{"machine_slot"}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	const machine, visit, other = "Reserve press-2 from 06:00 to 08:00", "Send a technician at 07:00 to the press", "Send a technician at 07:30 to the boiler"
	plan := func(says, capability, input string) string {
		return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + says + `"},"steps":[{"key":"it","capability":"` + capability + `","input":` + input + `}]}`
	}
	slot := plan(machine, "machine.reserve", `{"machine":"press-2","from":"2030-06-15T06:00:00","until":"2030-06-15T08:00:00"}`)
	w := newWorld(t, slot, plan(visit, "visit.request", `{"at":"2030-06-15T07:00:00"}`), plan(other, "visit.request", `{"at":"2030-06-15T07:30:00"}`), slot)
	w.interp.On(machine, InterpretWork).On(visit, InterpretWork).On(other, InterpretWork)
	w.catalog, w.trustReferences = catalog, true
	w.model.Refer("1", "none")
	w.providers = map[string]engine.Provider{
		"machine.reserve": numbering{&Restaurant{}, "plant.example", "M"}, "visit.request": numbering{&Restaurant{}, "service.example", "V"},
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	for _, ask := range []string{machine, visit, other} {
		w.ask(ask, "Done:")
	}
	w.eventually("the slot to be kept", func() bool { return w.count(`SELECT count(*) FROM robotelos_goal_effects`) == 1 })
	w.goes("slot/M-1")
	w.wantConcerned("machine_slot 2030-06-15T06:00 gone: visit 2030-06-15T07:00")
}

// Ten reminders with long texts would make a message that is too long to post. The question is asked all the same, with less in it, and when no
// model can write it the fixed words name them too.
func TestTC8_TheQuestionIsAskedWhateverIsMadeForIt(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*world)
		says string
	}{
		{"long texts", func(*world) {}, "no longer stands"},
		{"no model", func(w *world) { w.narr.FailFor(narrator.KindApprovalRequested) }, "Made for it earlier, and not changed: reminder 2030-06-15T17:00"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, _ := tableEvening(t, ReserveAnswer)
			for i := range 9 {
				id := fmt.Sprintf("L-%d", i)
				w.exec(`INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, source, type, external_id, starts_at, run_id, op_key)
					SELECT 'thing_' || md5($1), account_id, owner_id, agent_id, source, type, $1, starts_at, run_id, op_key FROM robotelos_things WHERE type = 'reminder' LIMIT 1`, id)
				w.exec(`INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key)
					SELECT account_id, owner_id, 'thing_' || md5($1), 'for', thing_id, 'chosen', run_id, op_key FROM robotelos_things WHERE external_id = 'R-1'`, id)
				w.exec(`INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source)
					SELECT account_id, 'resource', thing_id, 'text', to_json(repeat('long ', 40)), 'x' FROM robotelos_things WHERE external_id = $1`, id)
			}
			c.set(w)
			if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
				t.Fatalf("the report: %+v", got)
			}
			w.eventually("the person to be asked", func() bool { return w.saidTimes(nil, c.says) == 1 })
			got := w.approvalFacts()
			raw, _ := json.Marshal(got["made_for_it"])
			if list, _ := got["made_for_it"].([]any); len(list) < 2 || len(raw) > 1200 || got["made_for_it_more"] != true {
				t.Errorf("the question names %d things in %d bytes, more: %v", len(list), len(raw), got["made_for_it_more"])
			}
		})
	}
}

// The person was alone when they were asked, and somebody joined before they asked to hear it again: what they made elsewhere is counted now.
func TestTC9_WhoJoinsMeanwhileDoesNotHearThem(t *testing.T) {
	w, _ := tableEvening(t, planNoDinner)
	w.interp.On("Say that again", InterpretRepeat)
	group, err := w.client.StartGroup(w.ctx, "Evening", "concierge")
	if err != nil {
		t.Fatal(err)
	}
	var agent string
	for _, p := range group.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	if err := group.Send(w.ctx, askNoDinner, robotelos.Mention(agent)); err != nil {
		t.Fatal(err)
	}
	w.eventually("the question", func() bool { return w.saidTimes(nil, "yes or no") == 1 })
	w.wantConcerned("reminder 2030-06-15T17:00 ride 2030-06-15T18:00")
	if err := group.Invite(w.ctx, bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, group.ID()); err != nil {
		t.Fatal(err)
	}
	if err := group.Send(w.ctx, "Say that again", robotelos.Mention(agent)); err != nil {
		t.Fatal(err)
	}
	w.eventually("the question again", func() bool { return len(w.concerned()) == 2 })
	w.wantConcerned("reminder 2030-06-15T17:00 ride 2030-06-15T18:00", "2 private")
}

// The table is given up while the goal that booked it still waits for the yes to a taxi. The table is no effect of it that matters any more:
// the restaurant's report starts nothing, and nobody is told.
func TestTC10_WhatWasGivenUpBeforeItsGoalWasAchievedIsNotKept(t *testing.T) {
	const both = "Book a table for two at 19:00 and a taxi for 18:00"
	w := newWorld(t, tableThenTaxi, planNoDinner)
	taxi := w.catalog.(Catalog)[capabilities.TaxiBook]
	taxi.Approval = taskplanner.AskAlways
	w.catalog.(Catalog)[capabilities.TaxiBook] = taxi
	w.providers = map[string]engine.Provider{
		capabilities.RestaurantReserve: numbering{&Restaurant{}, "bistro.example", "R"},
		capabilities.TaxiBook:          numbering{&Restaurant{}, "taxi.example", "T"},
		capabilities.RestaurantCancel:  &ender{source: "bistro.example", result: `{"status":"cancelled","reservation_id":"R-1"}`},
	}
	w.interp.On(both, InterpretWork).On(askNoDinner, InterpretWork).On("go ahead", InterpretApprove)
	w.model.Refer("1")
	w.start(w.engine("engine-1", engine.Hooks{}))
	first := w.converse()
	first.say(both, "yes or no")
	c := w.converse()
	c.say(askNoDinner, "yes or no")
	w.decideOpen("APPROVE", "evt_yes")
	c.hear("Done:")
	first.say("go ahead", "Done:")
	w.eventually("the taxi to be kept as an effect", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key <> 'booking/R-1'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = 'booking/R-1' AND valid_until > now()`); n != 0 {
		t.Errorf("the table that was given up still matters: %d", n)
	}
	if got := w.observe(cancelled("booking/R-1", 1)); got.Applied || got.Followed != 0 {
		t.Errorf("the report of the table: %+v, want nothing kept and nothing started", got)
	}
}
