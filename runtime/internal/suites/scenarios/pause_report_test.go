//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// saidTimes counts the messages of the conversation that contain the text, after a moment in
// which a second one could still arrive. It reads the stored conversation, not what the test heard.
func (w *world) saidTimes(_ []string, text string) int {
	w.t.Helper()
	time.Sleep(700 * time.Millisecond)
	return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%` + text + `%'`)
}

// A run that stops by itself says so. Before, a run whose every branch was refused paused and the
// person heard "On it" and nothing more.
func TestARunThatStopsBecauseEverythingWasRefusedTellsThePersonOnceAndBooksNothing(t *testing.T) {
	w, _, o := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true, 3: true}}
	})
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask(askTable, "could not")
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})

	last := said[len(said)-1]
	if !strings.Contains(last, "refused") || !strings.Contains(last, "nothing") {
		t.Errorf("the message says it was refused and that nothing was done: %q", said)
	}
	for _, s := range said {
		if len(narrator.Guard(s)) != 0 || strings.Contains(s, "no table for") {
			t.Errorf("the message shows an identifier or the provider's own words: %q", s)
		}
	}
	if n := w.saidTimes(said, "could not"); n != 1 {
		t.Errorf("the person is told once: %d", n)
	}
	if n, _ := w.rest.Counts(); n != 0 {
		t.Errorf("%d tables took effect, want none", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%' AND state = 'SUCCEEDED'`); n != 1 {
		t.Errorf("the report is an Operation of the run, one per reason: %d", n)
	}
	if n := o.Count("robotelos.engine.pause_reports", "robotelos.reason", "refused"); n != 1 {
		t.Errorf("the report is counted by its reason: %d", n)
	}
	if leaks := o.Leaks("Book a table", "table for two or three", "no table for"); len(leaks) != 0 {
		t.Errorf("what a person or a provider said is in the telemetry: %v", leaks)
	}
}

// When the model cannot write the message, the person still hears the fixed sentence.
func TestARunThatStoppedIsReportedEvenWhenTheNarratorModelFails(t *testing.T) {
	w, _, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true, 3: true}}
	})
	w.narr.FailFor(narrator.KindWorkStopped)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask(askTable, "nothing was done")
	if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "nothing was done") }) {
		t.Errorf("the fixed sentence was posted: %q", said)
	}
}

// notRetrySafe is the restaurant catalog with a reservation that must not be repeated on a guess.
func notRetrySafe(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	for i := range defs {
		if defs[i].ID == "restaurant.reserve" {
			defs[i].RetrySafe = false
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// What is not known is said as not known: not as a failure and not as a success, and the call is
// not made again.
func TestARunThatCannotTellWhetherItWorkedSaysSoAndDoesNotRepeatIt(t *testing.T) {
	w := plannerWorld(t, ReserveAnswer)
	w.catalog = notRetrySafe(t)
	w.interp.On("Book a table for two at 19:00", InterpretWork)
	pk := &pickyRestaurant{Restaurant: w.rest, fail: map[int]bool{2: true}}
	w.providers = map[string]engine.Provider{"restaurant.reserve": pk, "taxi.book": w.taxi}
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask("Book a table for two at 19:00", "not sure")
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	last := said[len(said)-1]
	if strings.Contains(strings.ToLower(last), "booked") || strings.Contains(strings.ToLower(last), "done:") {
		t.Errorf("an unknown outcome is not told as a success: %q", last)
	}
	if pk.askedFor(2) != 1 {
		t.Errorf("the call that may have worked is not made again: %d", pk.askedFor(2))
	}
	if n := w.saidTimes(said, "not sure"); n != 1 {
		t.Errorf("the person is told once: %d", n)
	}
}

// The process dies after the report was posted and before its result was recorded: the next one
// sends the same Operation again, the conversation has the message once, and the run stops.
func TestAReportOfAStoppedRunIsPostedOnceWhateverHappensToTheProcess(t *testing.T) {
	w, _, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true, 3: true}}
	})
	a := w.start(w.engine("engine-A", crashAt("r/stop/", true)))
	c := w.converse()
	c.say(askTable, "On it")
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	said := c.hear("could not")
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if n := w.saidTimes(said, "could not"); n != 1 {
		t.Errorf("the message is in the conversation once: %d in %q", n, said)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%' AND state = 'SUCCEEDED'`); n != 1 {
		t.Errorf("one report, recorded once: %d", n)
	}
}
