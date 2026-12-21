//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// suspendRequest is the person's wish to wait, as the application records it.
func (w *world) pauseRequest(message string) engine.PauseRequest {
	w.t.Helper()
	account, conversation := w.ids()
	return engine.PauseRequest{AccountID: account, ConversationID: conversation, TriggerEventID: message, Reason: "later", By: w.starter()}
}

// The person says "wait" before anything was sent: the goal is suspended, nothing is sent however long the engine runs, and when the
// person says "go on" the same run sends it once and the goal is achieved. A pause is not an abandonment: the run, the goal and its
// plan are the same ones afterwards.
func TestASuspendedGoalSendsNothingUntilItIsResumed(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)

	app := pgtest.OpenDB(t, w.sch.App, 2)
	if rec, err := engine.RequestSuspend(context.Background(), app, w.pauseRequest("evt_wait")); err != nil || !rec.Created {
		t.Fatalf("%+v %v", rec, err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the goal to be suspended", func() bool {
		return w.str(`SELECT status FROM robotelos_goals`) == "SUSPENDED"
	})
	time.Sleep(4 * time.Second)
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("the provider was called while the goal was suspended: %d %d", n, inv)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "AUTHORIZED" {
		t.Errorf("the step that was not sent stays authorized, not cancelled: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "RUNNING" {
		t.Errorf("the run keeps running (so that a resume or an abandonment can be applied): %s", got)
	}
	c.hear("Paused")

	if rec, err := engine.RequestResume(context.Background(), app, w.pauseRequest("evt_go_on")); err != nil || !rec.Created {
		t.Fatalf("%+v %v", rec, err)
	}
	w.eventually("the goal to be achieved", func() bool {
		return w.str(`SELECT status FROM robotelos_goals`) == "ACHIEVED"
	})
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables took effect, want 1", n)
	}
	if got := w.str(`SELECT string_agg(type, ',' ORDER BY seq) FROM robotelos_goal_events`); got != "goal.proposed,goal.activated,goal.suspended,goal.resumed,goal.achieved" {
		t.Errorf("goal events %s", got)
	}
	if got := w.str(`SELECT string_agg(kind || '/' || status || '/' || outcome, ',' ORDER BY created_at) FROM robotelos_engine_commands`); got != "SUSPEND/APPLIED/SUSPENDED,RESUME/APPLIED/RESUMED" {
		t.Errorf("commands %s", got)
	}
}

// A pause that has nothing to pause is refused, not recorded; a pause that comes twice is one command; "go on" for a goal that is not
// paused is told as such.
func TestAPauseThatHasNothingToPauseIsRefusedAndOneThatComesTwiceIsOneCommand(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	app := pgtest.OpenDB(t, w.sch.App, 2)
	if _, err := engine.RequestSuspend(context.Background(), app, engine.PauseRequest{AccountID: "acct_1", ConversationID: "conv_none", TriggerEventID: "evt_1", By: "p"}); !errors.Is(err, engine.ErrNothingToPause) {
		t.Errorf("no run: %v", err)
	}

	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)
	first, err := engine.RequestSuspend(context.Background(), app, w.pauseRequest("evt_wait"))
	if err != nil || !first.Created {
		t.Fatalf("%+v %v", first, err)
	}
	second, err := engine.RequestSuspend(context.Background(), app, w.pauseRequest("evt_wait"))
	if err != nil || second.Created || second.CommandID != first.CommandID {
		t.Errorf("the same message names the same command: %+v %v", second, err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 1 {
		t.Errorf("%d commands, want 1", n)
	}
	// The goal is not suspended yet (the engine has not applied it), so "go on" has nothing to resume.
	if _, err := engine.RequestResume(context.Background(), app, w.pauseRequest("evt_go")); !errors.Is(err, engine.ErrNothingToResume) {
		t.Errorf("resume of a goal that is not suspended: %v", err)
	}
}

// A goal that waits can still be dropped: the person changes their mind while it is paused.
func TestASuspendedGoalCanStillBeAbandoned(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)
	app := pgtest.OpenDB(t, w.sch.App, 2)
	if _, err := engine.RequestSuspend(context.Background(), app, w.pauseRequest("evt_wait")); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the goal to be suspended", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "SUSPENDED" })

	c.send("Forget it")
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s, want ABANDONED", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("nothing may have been sent: %d %d", n, inv)
	}
}

// The person says "wait with that" and later "go on", in their own words: the interpreter turns it into acts, the agent records the
// wishes, and the engine does what the tests above show. The person is told twice, by the engine's reports.
func TestAPersonCanAskTheWorkToWaitAndToGoOn(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	w.interp.On("Wait with that", InterpretSuspend).On("Go on now", InterpretResume)
	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)

	// The agent says nothing of its own: the engine tells the person that the work waits.
	if err := c.conv.Send(w.ctx, "Wait with that"); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	c.hear("Paused")
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "SUSPENDED" {
		t.Fatalf("goal status %s, want SUSPENDED", got)
	}
	time.Sleep(3 * time.Second)
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("the provider was called while the work waited: %d %d", n, inv)
	}

	if err := c.conv.Send(w.ctx, "Go on now"); err != nil {
		t.Fatal(err)
	}
	c.hear("Going on")
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "ACHIEVED" })
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables took effect, want 1", n)
	}
}

// "Go on" when nothing waits is told as such, and nothing is recorded.
func TestGoingOnWhenNothingWaitsIsToldAndRecordsNothing(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	w.interp.On("Go on now", InterpretResume)
	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)
	c.say("Go on now", "nothing")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands, want none", n)
	}
}

// A fact that changes while the work waits is not lost and not answered with "nothing to change": the command stays pending, the run is
// left alone (no busy loop), and after "go on" the plan is revised as it would have been. The revision keeps the taxi: one that dropped it would
// be refused (issue 292), which is not what this test is about.
func TestAFactThatChangesWhileTheWorkWaitsIsAppliedAfterItGoesOn(t *testing.T) {
	w, _ := factWorld(t, TableThenTaxi, LaterTableAndTaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })

	app := pgtest.OpenDB(t, w.sch.App, 2)
	if _, err := engine.RequestSuspend(context.Background(), app, w.pauseRequest("evt_wait")); err != nil {
		t.Fatal(err)
	}
	w.eventually("the goal to be suspended", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "SUSPENDED" })
	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	if got := w.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); got != "PENDING" {
		t.Fatalf("the change waits for the work to go on, it is not refused: %s", got)
	}
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "1" {
		t.Fatalf("the plan is not revised while the work waits: %s", got)
	}

	if _, err := engine.RequestResume(context.Background(), app, w.pauseRequest("evt_go_on")); err != nil {
		t.Fatal(err)
	}
	// The revision keeps a taxi, for the later table, and asks for its yes: the person says it, and the run completes as it would have.
	w.eventually("the question for the new taxi after the resume", func() bool {
		return w.str(`SELECT plan_revision FROM robotelos_engine_runs`) == "2" && w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%yes or no%'`) == 2
	})
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete after the change was applied", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); got != "APPLIED/REVISED" {
		t.Errorf("the command was applied after the resume: %s", got)
	}
}
