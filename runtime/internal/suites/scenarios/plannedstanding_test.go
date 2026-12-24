//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The planner answers a request for work that is kept with a standing schedule (plan 3.21): the run of the request stores the standing
// goal and tells the person, and each round is an ordinary run with the task of the schedule as its request. Two unrelated sources, two
// kinds of schedule.

func standingAnswerOf(spec string) string {
	return `{"planFormat":"semantic-v2","status":"STANDING","standing":` + spec + `}`
}

func TestSG_ThePlannerSetsUpAStandingGoalAndEachRoundIsPlannedAnew(t *testing.T) {
	for _, c := range []struct {
		name, request, answer, round, task, schedule string
		read                                         func(*world) map[string]engine.Provider
	}{
		{
			"price every two hours", "Every two hours tell me the camera price, ten times", standingAnswerOf(`{"task":"Tell me the camera price","everySeconds":7200,"maxSlots":10}`),
			briefPlan(), "Tell me the camera price", `every_seconds = 7200 AND calendar IS NULL AND max_slots = 10 AND catch_up_window_seconds = 3600 AND jitter_seconds = 0`,
			func(*world) map[string]engine.Provider {
				return map[string]engine.Provider{"shop.price.get": &Source{Answers: prices(900)}}
			},
		},
		{
			"permit on weekdays", "Every weekday at 7 tell me the status of the permit", standingAnswerOf(`{"task":"Tell me the status of the permit","calendar":{"at":"07:00","days":[1,2,3,4,5]}}`),
			briefItemPlan(), "Tell me the status of the permit", `every_seconds IS NULL AND calendar->>'at' = '07:00' AND calendar->>'zone' = 'Europe/Berlin' AND max_slots = 0 AND catch_up_window_seconds = 3600 AND jitter_seconds = 60`,
			func(*world) map[string]engine.Provider {
				return map[string]engine.Provider{"catalog.item.get": &Source{Answers: []string{`{"status":"granted"}`}}}
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, c.answer, c.round)
			w.catalog = watchCatalog(t)
			w.providers = c.read(w)
			w.zone = "Europe/Berlin"
			w.interp.On(c.request, InterpretWork)
			w.start(w.engine("engine-1", engine.Hooks{}))
			said := w.ask(c.request, "Set up:")
			if last := said[len(said)-1]; !strings.Contains(last, c.task) || !strings.Contains(last, "until") {
				t.Errorf("the person was told %q, want the task and the end", last)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_standing_goals WHERE status = 'ACTIVE' AND request->>'text' = $1 AND `+c.schedule, c.task); n != 1 {
				t.Fatalf("%d standing goals with the task and the schedule, want 1", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
				t.Errorf("setting up made %d goals, want none: nothing is done yet", n)
			}
			w.eventually("the run that set it up to complete", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED' AND request->'slot' IS NULL`) == 1
			})
			// The first round falls due: it is a run of its own whose request is the task, planned and admitted like any other.
			// It falls due now, with no jitter, so that the test need not wait for it.
			w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() - interval '1 second', jitter_seconds = 0`)
			w.eventually("the first round to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'slot' IS NOT NULL AND request->>'text' = $1`, c.task); n != 1 {
				t.Errorf("%d rounds ask for the task, want 1", n)
			}
		})
	}
}

// A round cannot set up another schedule, whatever the planner answers: a schedule that makes schedules has no bound.
func TestSG_ARoundCannotSetUpAnotherSchedule(t *testing.T) {
	answer := standingAnswerOf(`{"task":"Tell me the camera price","everySeconds":3600}`)
	w := newWorld(t, answer) // every planning call answers with the schedule, the round's too
	w.catalog = watchCatalog(t)
	w.providers = map[string]engine.Provider{"shop.price.get": &Source{Answers: prices(900)}}
	w.interp.On("Every hour tell me the camera price", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Every hour tell me the camera price", "Set up:")
	w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() - interval '1 second'`)
	w.eventually("the round to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED' AND request->'slot' IS NOT NULL`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_standing_goals`); n != 1 {
		t.Errorf("%d standing goals, want 1: the round set up another", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = 'r/plan/unsupported'`); n != 1 {
		t.Errorf("%d rounds told the person that this cannot be done, want 1", n)
	}
}

// "Every morning" names no time. The person is asked for it, the answer is planned together with the request, and only then is there a
// schedule. Two unrelated sources; the second answers with the time and changes the days as well. In the third the model
// makes a time up, which the words it quotes do not show.
func TestSG_ATimeThatWasNotSaidIsAskedForBeforeThereIsASchedule(t *testing.T) {
	for _, c := range []struct{ name, request, answer, first, second, schedule string }{
		{
			"the price every day", "Every morning tell me the camera price", "at 7",
			`{"task":"Tell me the camera price","calendar":{"days":["every day"]}}`, `{"task":"Tell me the camera price","calendar":{"at":"07:00","days":["every day"]}}`,
			`calendar->>'at' = '07:00' AND coalesce(jsonb_array_length(calendar->'days'), 0) = 0`,
		},
		{
			"the permit on sundays", "On Sundays tell me the status of the permit", "18:30, and on Wednesdays too",
			`{"task":"Tell me the status of the permit","calendar":{"days":["sunday"]}}`, `{"task":"Tell me the status of the permit","calendar":{"at":"18:30","days":["sunday","wednesday"]}}`,
			`calendar->>'at' = '18:30' AND jsonb_array_length(calendar->'days') = 2`,
		},
		{
			"a time the model made up, in German", "Sag mir jeden Morgen den Preis der Kamera", "um 7 Uhr",
			`{"task":"Sag mir den Preis der Kamera","calendar":{"said":"jeden Morgen","repeats":"every day or week","at":"08:00","days":["every day"]}}`,
			`{"task":"Sag mir den Preis der Kamera","calendar":{"said":"um 7 Uhr","repeats":"every day or week","at":"07:00","days":["every day"]}}`,
			`calendar->>'at' = '07:00' AND NOT calendar ? 'said'`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, standingAnswerOf(c.first), standingAnswerOf(c.second))
			w.catalog = watchCatalog(t)
			w.providers = map[string]engine.Provider{"shop.price.get": &Source{Answers: prices(900)}, "catalog.item.get": &Source{Answers: []string{`{"status":"granted"}`}}}
			w.zone = "Europe/Berlin"
			w.interp.On(c.request, InterpretWork).On(c.answer, InterpretAnswer)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv := w.converse()
			conv.say(c.request, "Quick question")
			w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
			if n := w.count(`SELECT count(*) FROM robotelos_standing_goals`); n != 0 {
				t.Fatalf("%d schedules before the time was known, want none", n)
			}
			asks, _ := w.needsInput()["ask"].([]any)
			if len(asks) != 1 || !strings.Contains(asks[0].(map[string]any)["description"].(string), "time of day") {
				t.Errorf("asked for %v, want the time of day alone", w.needsInput())
			}
			conv.say(c.answer, "Set up:")
			if n := w.count(`SELECT count(*) FROM robotelos_standing_goals WHERE status = 'ACTIVE' AND ` + c.schedule); n != 1 {
				t.Errorf("%d schedules as the person said them, want 1", n)
			}
			if w.waits("OPEN") != 0 {
				t.Error("the question is still open")
			}
		})
	}
}

// A calendar repeats every week. "Every second Friday" and "the 15th of every month" set nothing up, and the person is told what can be done.
func TestSG_AScheduleThatACalendarCannotHoldIsNotSetUpAsAnotherOne(t *testing.T) {
	for _, c := range []struct{ request, answer string }{
		{"Sag mir jeden zweiten Freitag um 9 Uhr den Preis der Kamera", `{"task":"Sag mir den Preis der Kamera","calendar":{"said":"jeden zweiten Freitag um 9 Uhr","repeats":"every second week","at":"09:00","days":["friday"]}}`},
		{"On the 15th of every month at 10:00 tell me the status of the permit", `{"task":"Tell me the status of the permit","calendar":{"said":"On the 15th of every month at 10:00","repeats":"every month","at":"10:00","days":["every day"]}}`},
	} {
		t.Run(c.request, func(t *testing.T) {
			w := newWorld(t, standingAnswerOf(c.answer))
			w.catalog = watchCatalog(t)
			w.providers = map[string]engine.Provider{"shop.price.get": &Source{Answers: prices(900)}, "catalog.item.get": &Source{Answers: []string{`{"status":"granted"}`}}}
			w.interp.On(c.request, InterpretWork)
			w.start(w.engine("engine-1", engine.Hooks{}))
			if err := w.converse().conv.Send(w.ctx, c.request); err != nil {
				t.Fatal(err)
			}
			w.eventually("the person to be told", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = 'r/plan/unsupported' AND input::text LIKE '%on days of the week%'`) == 1
			})
			if n := w.count(`SELECT count(*) FROM robotelos_standing_goals`); n != 0 {
				t.Errorf("%d schedules, want none", n)
			}
		})
	}
}
