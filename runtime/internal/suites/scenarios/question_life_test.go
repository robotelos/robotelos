//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// hoursPass makes every open question that many hours older.
func (w *world) hoursPass(n int) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_engine_waits SET created_at = created_at - $1 * interval '1 hour', expires_at = expires_at - $1 * interval '1 hour' WHERE status = 'OPEN' AND kind IN ('APPROVAL', 'INPUT')`, n)
	// A pass that began before knows the earlier end of the question and puts the run to sleep until then. Wait for it, so that the wake
	// below reaches that run too.
	w.eventually("the passes under way to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING' AND lease_until > now()`) == 0
	})
	w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING' AND lease_until IS NULL AND wake_at > now()`)
}

// A question stays open for as long as its answer is of use (robotelos/robotelos#1052). A source reports at night that a booking was
// cancelled; the person says yes six hours later, and it is made again.
func TestAFollowUpQuestionIsStillOpenInTheMorning(t *testing.T) {
	for _, c := range successorCases() {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, c.answer)
			w.achievedOnce(c)
			w.eventually("the goal to be achieved", func() bool { return w.keptAndAchieved(c.key) })
			w.observe(cancelled(c.key, 1))
			w.eventually("the successor to ask", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
			})
			w.hoursPass(6)
			if err := w.decide("APPROVE", "evt_morning_yes"); err != nil {
				t.Fatalf("the yes in the morning: %v", err)
			}
			w.eventually("the booking to be made again", func() bool { n, _ := c.provider(w).Counts(); return n == 2 })
		})
	}
}

// Of a matter whose time nobody knows, the question lapses after the usual time.
func TestAQuestionWithoutAKnownTimeLapsesAsBefore(t *testing.T) {
	w := newWorld(t, searchPlan("00:00"))
	src := &venueSource{venues: dinnerVenues()}
	w.catalog, w.providers = dinnerCatalog(t), dinnerProviders(w, src)
	w.interp.On(dinnerSays, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.converse().send(dinnerSays)
	w.eventually("the question", func() bool { return w.openObligations() == 1 })
	w.hoursPass(1)
	w.eventually("the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := len(src.sent()); n != 0 {
		t.Errorf("searched %d times without the time", n)
	}
}

// remindersOf counts the facts with "reminder" that the narrator was given, by kind.
func (w *world) remindersOf(kind string) int {
	n := 0
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if again, _ := f.Data["reminder"].(bool); again && f.Kind == kind {
				n++
			}
		}
	}
	return n
}

// A long question is asked once more an hour before it lapses. The yes to it is the yes to the question, and unanswered it lapses.
func TestALongQuestionIsAskedOnceMoreBeforeItLapses(t *testing.T) {
	for _, answered := range []bool{true, false} {
		c := successorCases()[0]
		w := newWorld(t, c.answer)
		w.achievedOnce(c)
		w.eventually("the goal to be achieved", func() bool { return w.keptAndAchieved(c.key) })
		w.observe(cancelled(c.key, 1))
		asleep := func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_waits w JOIN robotelos_engine_runs r USING (run_id) WHERE w.kind = 'APPROVAL' AND w.status = 'OPEN' AND r.lease_until IS NULL AND r.wake_at > now()`) == 1
		}
		w.eventually("the successor to ask and sleep", asleep)
		if n := w.count(`SELECT (extract(epoch FROM w.expires_at - r.wake_at) / 60)::int FROM robotelos_engine_waits w JOIN robotelos_engine_runs r USING (run_id) WHERE w.kind = 'APPROVAL'`); n != 60 {
			t.Errorf("the run wakes %d minutes before the question lapses, want 60", n)
		}
		w.hoursPass(22)
		w.eventually("the run to sleep again", asleep)
		if n := w.remindersOf(narrator.KindApprovalRequested); n != 0 {
			t.Fatalf("%d reminders two hours before the end", n)
		}
		w.exec(`UPDATE robotelos_engine_waits SET created_at = created_at - interval '65 minutes', expires_at = expires_at - interval '65 minutes' WHERE status = 'OPEN' AND kind = 'APPROVAL'`)
		w.hoursPass(0)
		w.eventually("the reminder", func() bool { return w.remindersOf(narrator.KindApprovalRequested) == 1 && asleep() })
		w.hoursPass(0) // the run looks again and does not remind again
		w.eventually("the run to sleep again", asleep)
		if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/remind/%' AND state = 'SUCCEEDED'`); n != 1 {
			t.Errorf("%d reminders, want one", n)
		}
		if answered {
			if err := w.decide("APPROVE", "evt_late_yes"); err != nil {
				t.Fatal(err)
			}
			w.eventually("the booking to be made again", func() bool { n, _ := c.provider(w).Counts(); return n == 2 })
			continue
		}
		w.hoursPass(1)
		w.eventually("the question to lapse", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE status = 'EXPIRED'`) == 1
		})
		if n, _ := c.provider(w).Counts(); n != 1 {
			t.Errorf("%d bookings without a yes", n)
		}
	}
}

// A missing value of a booking whose time is known: the question stays open, is asked once more, and the answer still books.
func TestALongQuestionForAValueIsAskedOnceMore(t *testing.T) {
	const say, party = "Book a table on 15 June 2030 at 19:00", "For two"
	plan := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a table"},"steps":[{"key":"table","capability":"restaurant.reserve",
	  "input":{"date":"2030-06-15","time":"19:00","party_size":1},"provenance":{"date":{"source":"user","confidence":1,"quote":"15 June 2030"},
	  "time":{"source":"user","confidence":1,"quote":"19:00"},"party_size":{"source":"default","confidence":0,"quote":""}}}]}`
	w := newWorld(t, plan)
	w.interp.On(say, InterpretWork).On(party, InterpretValues("party_size", "2"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(say)
	w.eventually("the question", func() bool { return w.openObligations() == 1 })
	w.exec(`UPDATE robotelos_engine_waits SET created_at = created_at - interval '1410 minutes', expires_at = expires_at - interval '1410 minutes' WHERE status = 'OPEN' AND kind = 'INPUT'`)
	w.hoursPass(0)
	w.eventually("the reminder", func() bool { return w.remindersOf(narrator.KindPlanNeedsInput) == 1 })
	c.say(party, "Done:")
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d bookings, want one", n)
	}
}

// The definition of an agent says how long its questions stay open at most (robotelos/robotelos#1067): the same request is asked about
// for two hours by one agent and for three days by another, and for a day by one that says nothing.
func TestAnAgentSaysHowLongItsQuestionsStayOpen(t *testing.T) {
	for limit, minutes := range map[time.Duration]int{2 * time.Hour: 120, 72 * time.Hour: 72 * 60, 0: 24 * 60} {
		t.Run(limit.String(), func(t *testing.T) {
			c := successorCases()[0]
			w := newWorld(t, c.answer)
			w.agents = &fakeAgents{agent: engine.Agent{QuestionLimit: limit}}
			w.achievedOnce(c)
			w.eventually("the goal to be achieved", func() bool { return w.keptAndAchieved(c.key) })
			w.observe(cancelled(c.key, 1))
			open := `SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`
			w.eventually("the successor to ask", func() bool { return w.count(open) == 1 })
			if n := w.count(`SELECT round(extract(epoch FROM expires_at - created_at) / 60)::int FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`); n != minutes {
				t.Errorf("the question stays open for %d minutes, want %d", n, minutes)
			}
			w.hoursPass(3)
			if limit == 2*time.Hour {
				w.eventually("the question to lapse", func() bool { return w.count(open) == 0 })
				return
			}
			if err := w.decide("APPROVE", "evt_late_yes"); err != nil {
				t.Fatalf("the yes after three hours: %v", err)
			}
			w.eventually("the booking to be made again", func() bool { n, _ := c.provider(w).Counts(); return n == 2 })
		})
	}
}
