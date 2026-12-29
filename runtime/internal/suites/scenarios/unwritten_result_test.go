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
)

// A goal that was reached is always told (robotelos/robotelos#1050): the tries to write the message are spread, and when the model fails
// on every one of them the person gets a fixed sentence.

const doneFixed = "This is done"

// timePasses moves what the ledger knows of time back by d and wakes the runs, as if d had gone by.
func (w *world) timePasses(d time.Duration) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_engine_operations SET created_at = created_at - $1 * interval '1 second', updated_at = updated_at - $1 * interval '1 second'`, seconds(d))
	w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING' AND lease_until IS NULL AND wake_at > now()`)
}

const theResult = `SELECT coalesce(max(attempt), 0) FROM robotelos_engine_operations WHERE op_key LIKE 'r/%/achieved'`

func saidDone(said []string) int {
	n := 0
	for _, s := range said {
		if strings.Contains(s, doneFixed) {
			n++
		}
	}
	return n
}

func TestAReachedGoalIsToldAlsoWhenNoModelCanWriteIt(t *testing.T) {
	w := plannerWorld(t, TableForTwoOrThree)
	w.interp.On(askTable, InterpretWork)
	w.narr.FailFor(narrator.KindGoalAchieved)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(askTable)
	w.eventually("the message to be tried", func() bool { return w.count(theResult) >= 1 })
	time.Sleep(500 * time.Millisecond)
	if n := w.count(theResult); n >= engine.MaxReportAttempts {
		t.Errorf("the message was tried %d times within a second, want the tries spread", n)
	}
	w.eventually("the run to end", func() bool {
		w.timePasses(2 * time.Minute)
		return w.str(`SELECT status FROM robotelos_engine_runs`) != "RUNNING"
	})
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "COMPLETED" {
		t.Errorf("the run is %s, want COMPLETED: the person was told", got)
	}
	if said := c.hear(doneFixed); saidDone(said) != 1 {
		t.Errorf("the fixed sentence was not said once: %q", said)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables, want 1", n)
	}
}

func TestAReachedGoalIsToldByTheModelThatWorksAgain(t *testing.T) {
	w := plannerWorld(t, TableForTwoOrThree)
	w.interp.On(askTable, InterpretWork)
	w.narr.FailFor(narrator.KindGoalAchieved)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(askTable)
	w.eventually("the message to be tried twice", func() bool { return w.count(theResult) >= 2 })
	w.narr.Heal(narrator.KindGoalAchieved)
	w.eventually("the run to complete", func() bool {
		w.timePasses(time.Minute)
		return w.str(`SELECT status FROM robotelos_engine_runs`) == "COMPLETED"
	})
	said := c.hear("Done:")
	if saidDone(said) != 0 || slices.IndexFunc(said, func(s string) bool { return strings.Contains(s, "Done:") }) < 0 {
		t.Errorf("want the model's own message and no fixed one: %q", said)
	}
}

// A round told in the fixed sentence did not tell its news: the next round tells them as new.
func TestNewsThatNoModelCouldWriteAreToldInTheNextRound(t *testing.T) {
	d := familyDays()[0]
	wk := familyWeeks()[d.name]
	round := strings.Replace(familyPlan(d), d.task, wk.task, 1)
	w := newWorld(t, standingAnswerOf(`{"task":"`+wk.task+`","calendar":{"at":"18:00","days":[0]}}`), round, round)
	w.zone = "Europe/Berlin"
	w.catalog, w.providers = familyCatalog(t), familyProviders(w, &documentSource{docs: d.documents()}, d.calendar)
	w.interp.On(wk.request, InterpretWork)
	w.narr.FailFor(narrator.KindGoalAchieved)
	w.start(w.engine("engine-1", engine.Hooks{}))
	talk := w.converse()
	talk.send(wk.request)
	w.eventually("the weekly view to be set up", func() bool { return w.count(`SELECT count(*) FROM robotelos_standing_goals`) == 1 })
	rounds := func(n int) {
		t.Helper()
		w.dueNow()
		w.eventually("the round to be completed", func() bool {
			w.timePasses(2 * time.Minute)
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED' AND request->'slot' IS NOT NULL`) == n
		})
	}
	rounds(1)
	talk.hear(doneFixed)
	if n := w.count(`SELECT count(*) FROM robotelos_standing_told`); n != 0 {
		t.Errorf("%d entries are kept as told, but the person only heard that the round is done", n)
	}
	w.narr.Heal(narrator.KindGoalAchieved)
	rounds(2)
	if got, want := lastToldItems(w), strings.Join(wk.first, " | "); got != want {
		t.Errorf("round 2 told\n%s\nwant\n%s", got, want)
	}
	if got := lastToldBefore(w); got != 0 {
		t.Errorf("round 2 left out %d as told before, want none", got)
	}
}
