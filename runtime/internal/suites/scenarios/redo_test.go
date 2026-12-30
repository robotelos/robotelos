//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Only what was undone is done again (ADR 0052 decision 4, ADR 0059 decision 14, plan 3.72). A table and something else are asked for in one
// request, and the restaurant cancels the table. The person is asked about the table alone, no model plans it, and what else was done stays
// as it is and is said to stand, with things kept or not.

const askEvening = "Book a table for two at 19:00 on 2030-06-15 and a taxi at 18:30, and remind me at 17:00: Pack the present"

func eveningPlan(taxi, reminder string) string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"An evening out"},"steps":[
	  {"key":"table","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
	  {"key":"` + taxi + `","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"}},
	  {"key":"` + reminder + `","capability":"reminder.create","input":{"text":"Pack the present","at":"2030-06-15T17:00:00"}}]}`
}

type eveningMade struct {
	*world
	table, taxi *Restaurant
}

// eveningOut has the table, the taxi and the reminder of one request. A planner that was asked again would name the steps in another way,
// which books what still stands a second time.
func eveningOut(t *testing.T, set func(*world), hooks ...engine.Hooks) eveningMade {
	t.Helper()
	w := newWorld(t, eveningPlan("taxi", "remind"), eveningPlan("ride", "note"))
	w.catalog = RestaurantCatalog()
	remind, _ := capabilities.Registry().Lookup(capabilities.ReminderCreate)
	w.catalog.(Catalog)[remind.ID] = remind
	reminders, err := capabilities.NewReminders(pgtest.OpenDB(t, w.sch.Engine, 2), "UTC")
	if err != nil {
		t.Fatal(err)
	}
	e := eveningMade{w, &Restaurant{}, &Restaurant{}}
	w.providers = map[string]engine.Provider{
		capabilities.RestaurantReserve: numbering{e.table, "bistro.example", "R"},
		capabilities.TaxiBook:          numbering{e.taxi, "taxi.example", "T"},
		capabilities.ReminderCreate:    reminders,
	}
	w.interp.On(askEvening, InterpretWork)
	if set != nil {
		set(w)
	}
	w.start(w.engine("engine-1", append(hooks, engine.Hooks{})[0]))
	w.ask(askEvening, "Done:")
	w.eventually("the evening to be kept", func() bool { return w.keptAndAchieved("booking/R-1") && w.keptAndAchieved("taxi/T-1") })
	return e
}

func (e eveningMade) want(tables, taxis int) {
	e.t.Helper()
	r, _ := e.table.Counts()
	x, _ := e.taxi.Counts()
	if n := e.count(`SELECT count(*) FROM robotelos_reminders`); r != tables || x != taxis || n != 1 {
		e.t.Errorf("%d tables, %d taxis, %d reminders were made, want %d, %d and 1", r, x, n, tables, taxis)
	}
}

// standing are the values of what the last fact of the kind says still stands.
func (w *world) standing(kind string) []string {
	w.t.Helper()
	var last map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == kind {
				last = f.Data
			}
		}
	}
	raw, _ := json.Marshal(last["still_stands"])
	var list []struct {
		What    string
		Details map[string]any
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, s := range list {
		if s.What == "" {
			w.t.Errorf("what still stands is not named: %s", raw)
		}
		at, _ := s.Details["time"].(string)
		if at == "" {
			at, _ = s.Details["at"].(string)
		}
		out = append(out, at)
	}
	return out
}

// questionsTold are the questions for a yes that the narrator was given. A question is open before it is put into words.
func (w *world) questionsTold() int {
	n := 0
	for _, r := range w.narr.Requests() {
		if slices.ContainsFunc(r.Facts, func(f narrator.Fact) bool { return f.Kind == narrator.KindApprovalRequested }) {
			n++
		}
	}
	return n
}

// asksAgain waits for the question of that number and returns the time it is about.
func (w *world) asksAgain(waits int) string {
	w.t.Helper()
	w.eventually("the next question", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == waits && w.approvalStatus() == "OPEN/" && w.questionsTold() >= waits
	})
	return w.str(`SELECT payload->'details'->>'time' FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`)
}

func (w *world) successorsEnd(n int) {
	w.t.Helper()
	w.eventually("the successors to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE (request::jsonb)->>'follows' IS NOT NULL AND status <> 'RUNNING'`) == n
	})
}

const taxiTime, reminderTime = "18:30", "2030-06-15T17:00:00"

func TestRD1_OnlyTheCancelledTableIsBookedAgain(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		tables       int
		set          func(*world)
	}{
		{"yes", "APPROVE", 2, nil},
		{"yes, no things kept", "APPROVE", 2, func(w *world) { w.noThings = true }},
		{"no", "REJECT", 1, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := eveningOut(t, c.set)
			calls := w.model.Calls()
			if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
				t.Fatalf("the report: %+v, want one successor", got)
			}
			if at := w.asksAgain(1); at != "19:00" {
				t.Errorf("the question is about %q, want the table", at)
			}
			w.want(1, 1)
			if got := w.standing(narrator.KindApprovalRequested); !slices.Equal(got, []string{taxiTime, reminderTime}) {
				t.Errorf("the question says that %q still stand, want the taxi and the reminder", got)
			}
			w.decideOpen(c.answer, "evt_again")
			w.successorsEnd(1)
			w.want(c.tables, 1)
			if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 1 {
				t.Errorf("the person was asked %d times, want once", n)
			}
			if w.model.Calls() != calls {
				t.Errorf("a planner was asked %d times, want never", w.model.Calls()-calls)
			}
			views, err := engine.GoalViews(w.ctx, w.appDB(), alice.Account, w.str(`SELECT conversation_id FROM robotelos_engine_runs LIMIT 1`), alice.ID, engine.Owner{})
			if err != nil || len(views) != 1 {
				t.Fatalf("the goals to ask about: %+v %v, want one", views, err)
			}
			done := slices.Sorted(slices.Values(views[0].Done))
			want := []string{"remind", "table", "taxi"}
			if c.answer == "REJECT" {
				want = []string{"remind", "taxi"}
			}
			if !slices.Equal(done, want) {
				t.Errorf("the status says %q were done, want %q", done, want)
			}
			if c.answer == "APPROVE" {
				w.eventually("the person to hear it", func() bool { return w.saidTimes(nil, "did it again") == 1 })
				if got := w.standing(narrator.KindGoalAchieved); !slices.Equal(got, []string{taxiTime, reminderTime}) {
					t.Errorf("the report says that %q still stand, want the taxi and the reminder", got)
				}
			}
		})
	}
}

// The new table is cancelled too, and then the taxi: each is asked about alone, whatever goal had made it.
func TestRD2_WhatIsUndoneAgainIsStillAskedAboutAlone(t *testing.T) {
	w := eveningOut(t, nil)
	calls := w.model.Calls()
	for i, c := range []struct {
		key, at       string
		tables, taxis int
		stands        []string
	}{
		{"booking/R-1", "19:00", 2, 1, []string{taxiTime, reminderTime}},
		{"booking/R-2", "19:00", 3, 1, []string{taxiTime, reminderTime}},
		{"taxi/T-1", "18:30", 3, 2, []string{reminderTime, "19:00"}},
	} {
		if got := w.observe(cancelled(c.key, 1)); got.Followed != 1 {
			t.Fatalf("the report about %s: %+v, want one successor", c.key, got)
		}
		if at := w.asksAgain(i + 1); at != c.at {
			t.Errorf("after %s the question is about %q, want %q", c.key, at, c.at)
		}
		if got := w.standing(narrator.KindApprovalRequested); !slices.Equal(got, c.stands) {
			t.Errorf("after %s the question says that %q still stand, want %q", c.key, got, c.stands)
		}
		w.decideOpen("APPROVE", "evt_"+strings.Repeat("y", i+1))
		w.successorsEnd(i + 1)
		w.want(c.tables, c.taxis)
	}
	if w.model.Calls() != calls {
		t.Errorf("a planner was asked %d times, want never", w.model.Calls()-calls)
	}
}

// Both are cancelled at once: two questions, each about one of them, and neither says that the other still stands.
func TestRD3_BothCancelledAtOnceAreTwoQuestions(t *testing.T) {
	w := eveningOut(t, nil)
	for _, key := range []string{"booking/R-1", "taxi/T-1"} {
		if got := w.observe(cancelled(key, 1)); got.Followed != 1 {
			t.Fatalf("the report about %s: %+v, want one successor", key, got)
		}
	}
	w.eventually("both questions", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 2 && w.questionsTold() == 2
	})
	if got := w.str(`SELECT string_agg(payload->'details'->>'time', ' ' ORDER BY payload->'details'->>'time') FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "18:30 19:00" {
		t.Errorf("the questions are about %q", got)
	}
	if got := w.standing(narrator.KindApprovalRequested); !slices.Equal(got, []string{reminderTime}) {
		t.Errorf("the last question says that %q still stand, want the reminder alone", got)
	}
	w.want(1, 1)
}

// The table was the second choice. Both choices are open again, in their order.
func TestRD4_ASecondChoiceIsDoneAgainWithTheFirst(t *testing.T) {
	w, pk, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true}}
	})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "Done:")
	w.eventually("the table to be kept", func() bool { return w.keptAndAchieved("booking/R-1") })
	calls := w.model.Calls()
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v, want one successor", got)
	}
	w.asksAgain(1)
	w.decideOpen("APPROVE", "evt_first")
	w.asksAgain(2)
	w.decideOpen("APPROVE", "evt_second")
	w.successorsEnd(1)
	if pk.askedFor(2) != 2 || pk.askedFor(3) != 2 || w.model.Calls() != calls {
		t.Errorf("asked for two %d and for three %d times with %d planner calls, want 2, 2 and none", pk.askedFor(2), pk.askedFor(3), w.model.Calls()-calls)
	}
}

// What cannot be done again is told, with nothing planned in its place: the account may no longer book tables.
func TestRD5_WhatCannotBeDoneAgainIsToldAndNothingIsBooked(t *testing.T) {
	w := eveningOut(t, nil)
	calls := w.model.Calls()
	w.policy.Deny(capabilities.RestaurantReserve)
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v, want one successor", got)
	}
	w.successorsEnd(1)
	var told map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindWorkStopped {
				told = f.Data
			}
		}
	}
	if effects, _ := told["effects"].([]any); told["reason"] != narrator.StopUndone || len(effects) != 2 {
		t.Errorf("the person is told %v, want that it was undone and the two that stand", told)
	}
	w.want(1, 1)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 || w.model.Calls() != calls {
		t.Errorf("%d questions and %d planner calls, want none", n, w.model.Calls()-calls)
	}
}

// The person changes the time in their answer. The planner of that change is shown the taxi and the reminder as done.
func TestRD6_AChangeOfWhatIsDoneAgainKnowsWhatStillStands(t *testing.T) {
	w := eveningOut(t, nil)
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v, want one successor", got)
	}
	w.asksAgain(1)
	account, conversation := w.ids()
	if _, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_later", Words: "Make it 20:00", By: w.starter()}); err != nil {
		t.Fatal(err)
	}
	var in struct{ Input taskplanner.PlanningInput }
	w.eventually("the planner to be asked", func() bool {
		raw := w.str(`SELECT max(o.input::text) FROM robotelos_engine_operations o JOIN robotelos_engine_runs r USING (run_id) WHERE (r.request::jsonb)->>'follows' IS NOT NULL AND o.kind = 'model'`)
		return raw != "" && json.Unmarshal([]byte(raw), &in) == nil
	})
	var done []string
	for _, d := range in.Input.Done {
		done = append(done, d.Capability)
	}
	if slices.Sort(done); !slices.Equal(done, []string{capabilities.ReminderCreate, capabilities.TaxiBook}) {
		t.Errorf("the planner is shown %q as done, want the taxi and the reminder", done)
	}
}

// An engine dies before the question is told, and another one after the table was booked again and before that was recorded: one question,
// one new table.
func TestRD7_CrashesAskOnceAndBookOnce(t *testing.T) {
	var cancelledNow, asking, booking atomic.Bool
	hooks := engine.Hooks{
		AfterIntent: func(string) error {
			if cancelledNow.Load() && asking.CompareAndSwap(false, true) {
				return engine.ErrCrash
			}
			return nil
		},
		AfterDispatch: func(key string) error {
			if cancelledNow.Load() && strings.Contains(key, "table") && booking.CompareAndSwap(false, true) {
				return engine.ErrCrash
			}
			return nil
		},
	}
	w := eveningOut(t, nil, hooks)
	cancelledNow.Store(true)
	for i := 2; i <= 4; i++ {
		w.start(w.engine(fmt.Sprintf("engine-%d", i), hooks))
	}
	for range 2 {
		w.observe(cancelled("booking/R-1", 1))
	}
	w.asksAgain(1)
	w.decideOpen("APPROVE", "evt_yes")
	w.successorsEnd(1)
	w.want(2, 1)
	if !asking.Load() || !booking.Load() {
		t.Errorf("the engines did not die where the test wants it: question %v, booking %v", asking.Load(), booking.Load())
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 1 {
		t.Errorf("the person was asked %d times, want once", n)
	}
}

// The person gave the size of the party when they were asked. The new table has it too, and nobody asks for it again.
func TestRD8_AValueThatWasAskedForIsNotAskedForAgain(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	account, conversation, starter, o := w.waiting()
	if _, err := w.answer(account, conversation, o, starter, "evt_four", o.Version, map[string]string{"party_size": "4"}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the table to be kept", func() bool { return w.keptAndAchieved("booking/R-1") })
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v, want one successor", got)
	}
	w.asksAgain(1)
	if got := w.str(`SELECT payload->'details'->>'party_size' FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "4" {
		t.Errorf("the question is about a table for %s, want 4", got)
	}
	if n := w.model.Calls(); n != 1 {
		t.Errorf("%d planner calls, want the first alone", n)
	}
}

// The plan of the earlier run is damaged (robotelos/robotelos#1056): the person is told once, and nothing is booked or tried again and again.
func TestRD9_ADamagedPlanIsToldAndNotTriedForever(t *testing.T) {
	w := eveningOut(t, nil)
	w.exec(`UPDATE robotelos_engine_runs SET plan = jsonb_set(plan::jsonb, '{digest}', '"other"')::json WHERE plan IS NOT NULL`)
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v, want one successor", got)
	}
	w.successorsEnd(1)
	w.eventually("the person to be told", func() bool { return w.saidTimes(nil, "The other side cancelled") == 1 })
	w.want(1, 1)
}
