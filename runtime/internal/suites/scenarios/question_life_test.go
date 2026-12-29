//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// hoursPass makes every open question that many hours older.
func (w *world) hoursPass(n int) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_engine_waits SET expires_at = expires_at - $1 * interval '1 hour' WHERE status = 'OPEN' AND kind IN ('APPROVAL', 'INPUT')`, n)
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
