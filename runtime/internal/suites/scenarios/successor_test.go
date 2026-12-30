//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The horizon and the successor of an achieved goal (ADR 0052 decisions 4 and 5, robotelos/robotelos#835, plan 3.26). A booking the
// person asked for is made and the goal is achieved. Its provider later reports it cancelled, under the key the capability declares.
// Before the time of the booking that starts one successor run that does the work again, whose goal follows the old one; the old goal
// stays ACHIEVED with the undo in its journal. After that time, for a duplicate, for another account, or for a value that does not
// say cancelled, nothing starts and no model is called. Two unrelated providers: a restaurant and a taxi company.

type successorCase struct {
	name, ask, answer, key string
	provider               func(*world) *Restaurant
}

func successorCases() []successorCase {
	return []successorCase{
		{
			"table", "Book a table for two at 19:00", ReserveAnswer, "booking/R-1",
			func(w *world) *Restaurant { return w.rest },
		},
		{
			"taxi", "Book a taxi for 18:00", `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi at 18:00"},
			  "steps":[{"key":"taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:00"}}]}`, "taxi/R-1",
			func(w *world) *Restaurant { return w.taxi },
		},
	}
}

// achievedOnce asks for the work and waits until its goal is achieved and the effect is kept.
func (w *world) achievedOnce(c successorCase) {
	w.t.Helper()
	w.interp.On(c.ask, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(c.ask, "Done:")
	w.eventually("the effect to be kept", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = $1 AND undone_at IS NULL`, c.key) == 1
	})
}

// keptAndAchieved says that the goal which booked the effect of the key is achieved. An effect is kept as soon as its step succeeds
// (robotelos/robotelos#1006), so a report that is to start a successor comes after this.
func (w *world) keptAndAchieved(key string) bool {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_goal_effects e JOIN robotelos_goals g USING (goal_id) WHERE e.key = $1 AND e.undone_at IS NULL AND g.status = 'ACHIEVED'`, key) == 1
}

// yesToTheSuccessor waits until the successor asks, checks that nothing was booked again before the yes, and says yes: nobody started
// that run, so it writes nothing unasked (ADR 0052 decision 6, robotelos/robotelos#878).
func (w *world) yesToTheSuccessor(c successorCase) {
	w.t.Helper()
	w.eventually("the successor to ask", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	time.Sleep(300 * time.Millisecond) // a booking sent before the yes would show now
	if n, _ := c.provider(w).Counts(); n != 1 {
		w.t.Fatalf("%d bookings before the yes to the successor, want the first only", n)
	}
	if err := w.decide("APPROVE", "evt_again_yes"); err != nil {
		w.t.Fatal(err)
	}
}

// alsoKept makes one more achieved goal that names the effect of the key, kept until the given interval from now. Its run is the first
// run of the test, so that a successor of it asks the same again.
func (w *world) alsoKept(key, goal, until string) {
	w.t.Helper()
	w.exec(`INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision)
		SELECT $1, account_id, conversation_id, objective, criteria, 'ACHIEVED', 3, 1 FROM robotelos_goals WHERE follows_goal_id IS NULL LIMIT 1`, goal)
	w.exec(`INSERT INTO robotelos_goal_effects (account_id, key, goal_id, run_id, capability, valid_until, undone_when)
		SELECT account_id, $1, $2, run_id, capability, now() + $3::interval, undone_when FROM robotelos_goal_effects WHERE key = $1 LIMIT 1`, key, goal, until)
}

func cancelled(key string, version int64) engine.Observation {
	return engine.Observation{Key: key, Version: version, Value: []byte(`{"status":"cancelled"}`), Source: "provider"}
}

// S34a: the provider cancels before the time: one successor, one new booking, the old goal stays achieved and is followed.
func TestS34a_ACancelBeforeTheTimeStartsOneSuccessorThatBooksAgain(t *testing.T) {
	for _, c := range successorCases() {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, c.answer)
			w.achievedOnce(c)
			p := c.provider(w)
			if got := w.observe(cancelled(c.key, 1)); !got.Applied || got.Followed != 1 {
				t.Fatalf("the cancel: %+v, want kept and one successor", got)
			}
			w.yesToTheSuccessor(c)
			w.eventually("the successor to be achieved", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED' AND follows_goal_id IS NOT NULL`) == 1
			})
			if n, _ := p.Counts(); n != 2 {
				t.Errorf("%d bookings, want the first and the new one", n)
			}
			old := w.str(`SELECT follows_goal_id FROM robotelos_goals WHERE follows_goal_id IS NOT NULL`)
			if got := w.str(`SELECT status FROM robotelos_goals WHERE goal_id = $1`, old); got != "ACHIEVED" {
				t.Errorf("the old goal is %s, want it still ACHIEVED", got)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_goal_events WHERE goal_id = $1 AND type = 'goal.undone' AND data->>'effect' = $2`, old, c.key); n != 1 {
				t.Errorf("%d undo events on the old goal, want 1", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->>'follows' = $1 AND request->>'class' = 'background'`, old); n != 1 {
				t.Errorf("%d successor runs, want one in the background", n)
			}
			// The new booking is an effect of its own, which a later cancel can follow in turn.
			if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = $1 AND undone_at IS NULL`, strings.TrimSuffix(c.key, "1")+"2"); n != 1 {
				t.Errorf("the new booking is not kept as an effect")
			}
			if n := w.saidTimes(nil, "Done:"); n != 2 {
				t.Errorf("the person heard Done %d times, want 2: the first booking and the new one", n)
			}
			if n := w.saidTimes(nil, "did it again"); n != 1 {
				t.Errorf("the person was told %d times that it was done again, want once", n)
			}
			// A person who asks how it stands is told of one goal, the one that did it again (robotelos/robotelos#855).
			views, err := engine.GoalViews(w.ctx, w.appDB(), alice.Account, w.str(`SELECT conversation_id FROM robotelos_engine_runs LIMIT 1`), alice.ID, engine.Owner{})
			if err != nil || len(views) != 1 || views[0].State != engine.GoalAchieved || views[0].RunID != w.str(`SELECT run_id FROM robotelos_engine_runs WHERE request->>'follows' = $1`, old) {
				t.Errorf("the goals to ask about: %+v %v, want the successor only", views, err)
			}
		})
	}
}

// S34b: the same cancel after the time of the booking: nothing is kept, nothing starts, no model is called.
func TestS34b_ACancelAfterTheTimeStartsNothing(t *testing.T) {
	for _, c := range successorCases() {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, c.answer)
			w.achievedOnce(c)
			w.exec(`UPDATE robotelos_goal_effects SET valid_until = now() - interval '1 minute'`)
			calls := w.model.Calls()
			if got := w.observe(cancelled(c.key, 1)); got.Applied || got.Followed != 0 {
				t.Fatalf("a cancel after the time: %+v, want not kept and nothing started", got)
			}
			time.Sleep(time.Second)
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 1 || w.model.Calls() != calls {
				t.Errorf("%d runs and %d more model calls, want only the first run and none", n, w.model.Calls()-calls)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_goal_events WHERE type = 'goal.undone'`); n != 0 {
				t.Errorf("%d undo events after the time", n)
			}
			// Another achieved goal names the same effect and its time has not passed: a later cancel follows that one only.
			w.alsoKept(c.key, "goal_also", "1 day")
			if got := w.observe(cancelled(c.key, 2)); got.Followed != 1 {
				t.Fatalf("a cancel with one effect in time and one past it: %+v, want one successor", got)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_goal_events WHERE type = 'goal.undone' AND goal_id <> 'goal_also'`); n != 0 {
				t.Errorf("the goal whose time passed got %d undo events", n)
			}
		})
	}
}

// S34c: the cancel delivered twice, a newer report that it is still confirmed, and a cancel for another account: one successor, or none.
func TestS34c_DuplicatesOtherValuesAndOtherAccountsStartNoSecondSuccessor(t *testing.T) {
	for _, c := range successorCases() {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, c.answer)
			w.achievedOnce(c)
			still := engine.Observation{Key: c.key, Version: 1, Value: []byte(`{"status":"confirmed"}`), Source: "provider"}
			if got := w.observe(still); !got.Applied || got.Followed != 0 {
				t.Fatalf("a report that it holds: %+v, want kept and nothing started", got)
			}
			foreign := cancelled(c.key, 9)
			foreign.AccountID = "acct_other"
			if got := w.observe(foreign); got.Applied || got.Followed != 0 {
				t.Fatalf("a cancel for another account: %+v, want nothing", got)
			}
			if got := w.observe(cancelled(c.key, 2)); got.Followed != 1 {
				t.Fatalf("the cancel: %+v, want one successor", got)
			}
			for _, v := range []int64{2, 1, 3} { // the same, an older, and a newer cancel of an effect that is undone already
				if got := w.observe(cancelled(c.key, v)); got.Followed != 0 {
					t.Fatalf("version %d after the cancel: %+v, want no second successor", v, got)
				}
			}
			w.yesToTheSuccessor(c)
			w.eventually("the successor to be achieved", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED' AND follows_goal_id IS NOT NULL`) == 1
			})
			// Another achieved goal names the same effect: a newer cancel follows that one, and never the goal that was followed already.
			w.alsoKept(c.key, "goal_also", "1 day")
			if got := w.observe(cancelled(c.key, 4)); got.Followed != 1 {
				t.Fatalf("a newer cancel with one more effect of the key: %+v, want one successor", got)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_goal_events WHERE type = 'goal.undone' AND goal_id <> 'goal_also'`); n != 1 {
				t.Errorf("the goal that was followed got %d undo events, want its first only", n)
			}
			time.Sleep(500 * time.Millisecond)
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->>'follows' IS NOT NULL AND request->>'follows' <> 'goal_also'`); n != 1 {
				t.Errorf("%d successor runs of the first goal, want 1", n)
			}
		})
	}
}

// S34d: a report alone books nothing (robotelos/robotelos#880). The provider says cancelled although the booking stands: the person is
// told that this was reported and not checked, says no, and there is still one booking. A source that reports a key that is not its own
// reaches nobody: nothing is stored, nothing starts, no model is called.
func TestS34d_AReportAloneBooksNothing(t *testing.T) {
	for _, c := range successorCases() {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, c.answer)
			w.achievedOnce(c)
			calls := w.model.Calls()
			body := fmt.Sprintf(`{"key":%q,"version":1,"value":{"status":"cancelled"}}`, c.key)
			if code := deliver(t, w.ingress(), "shop", alice.Account, "d-foreign", shopSecret, time.Now(), body); code != http.StatusForbidden {
				t.Errorf("a shop reports a booking: %d, want it refused", code)
			}
			time.Sleep(500 * time.Millisecond) // a delivery that was stored would be taken now
			if n := w.count(`SELECT count(*) FROM robotelos_observation_inbox`) + w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->>'follows' IS NOT NULL`); n != 0 || w.model.Calls() != calls {
				t.Fatalf("a report of a foreign source left %d rows and %d model calls, want none", n, w.model.Calls()-calls)
			}

			// An allowance that covers the booking does not answer the question: the report is not checked.
			capability := w.str(`SELECT capability FROM robotelos_goal_effects WHERE key = $1`, c.key)
			if _, err := engine.Allow(w.ctx, pgtest.OpenDB(t, w.sch.Engine, 2), allowFor(capability, `[{"field":"date","op":"eq","value":"2030-06-15"}]`)("")); err != nil {
				t.Fatal(err)
			}
			if got := w.observe(cancelled(c.key, 1)); got.Followed != 1 {
				t.Fatalf("the report: %+v, want one successor", got)
			}
			w.eventually("the person to be asked", func() bool { return w.saidTimes(nil, "I was told that it no longer stands") == 1 })
			if err := w.decide("REJECT", "evt_again_no"); err != nil {
				t.Fatal(err)
			}
			w.eventually("the successor to end", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->>'follows' IS NOT NULL AND status <> 'RUNNING'`) == 1
			})
			if n, _ := c.provider(w).Counts(); n != 1 {
				t.Errorf("%d bookings after a report and a no, want the first only", n)
			}
		})
	}
}
