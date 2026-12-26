//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func cancelWorld(t *testing.T, planner ...string) *world {
	t.Helper()
	// The check asks back a time nobody said: the request names the 19:00 of the scripted plan.
	w := plannerWorld(t, planner...)
	w.interp.On("Book a table for two at 19:00", InterpretWork).On("Forget it", InterpretCancel)
	return w
}

// crashAt returns hooks that stop the engine once, at the first operation whose key has the prefix.
func crashAt(prefix string, after bool) engine.Hooks {
	var once sync.Once
	hook := func(key string) error {
		if !strings.HasPrefix(key, prefix) {
			return nil
		}
		var err error
		once.Do(func() { err = engine.ErrCrash })
		return err
	}
	if after {
		return engine.Hooks{AfterDispatch: hook}
	}
	return engine.Hooks{AfterIntent: hook}
}

func (w *world) crashed(ch <-chan error) {
	w.t.Helper()
	select {
	case err := <-ch:
		if !errors.Is(err, engine.ErrCrash) {
			w.t.Fatalf("the engine stopped with %v, want the simulated crash", err)
		}
	case <-time.After(20 * time.Second):
		w.t.Fatal("the engine never reached the crash point")
	}
}

// The person changes their mind before anything was sent: the intent is cancelled and never
// dispatched, the goal is abandoned, and the person is told what was stopped.
func TestAbandoningBeforeAnythingIsSentCancelsTheIntent(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("nothing may have been sent: %d %d", n, inv)
	}

	c.send("Forget it")
	// The agent records the wish on its own time: an engine started before it would send the step.
	w.eventually("the wish to stop to be recorded", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ABANDON'`) == 1
	})
	w.start(w.engine("engine-B", engine.Hooks{}))
	said := c.hear("Stopped")
	if strings.Contains(said[len(said)-1], "Already done") {
		t.Errorf("nothing was done, so none is said to be: %q", said)
	}
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called after the cancellation: %d %d", n, inv)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s, want ABANDONED", got)
	}
	if got := w.str(`SELECT string_agg(type, ',' ORDER BY seq) FROM robotelos_goal_events`); got != "goal.proposed,goal.activated,goal.abandoned" {
		t.Errorf("goal events %s", got)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "CANCELLED" {
		t.Errorf("the operation that was never sent is %s, want CANCELLED", got)
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands`); got != "APPLIED/ABANDONED" {
		t.Errorf("command %s", got)
	}
}

// The effect had already happened when the abandonment was applied (the first process was
// still inside the provider): the effect stays, is not recorded as a result of the goal, and the
// person is told it was done.
func TestAbandoningWhileAnEffectIsInFlightKeepsTheEffectAndTellsTheTruth(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	hold := &holdingRestaurant{Restaurant: w.rest, release: make(chan struct{}), ignoreCancel: true}
	t.Cleanup(hold.Release)
	w.providers = map[string]engine.Provider{"restaurant.reserve": hold}
	w.start(w.engine("engine-A", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.eventually("the provider to be inside the call", func() bool { return hold.Entered() })

	c.send("Forget it")
	w.start(w.engine("engine-B", engine.Hooks{}))
	said := c.hear("Stopped")
	if !strings.Contains(said[len(said)-1], "Already done") {
		t.Errorf("the person must be told what was done anyway: %q", said)
	}
	hold.Release() // the first process comes back from the provider with its late result
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n, inv := w.rest.Counts(); n != 1 || inv != 1 {
		t.Errorf("the effect happened once and was never repeated: %d reservations, %d calls", n, inv)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("a late result must not change the goal: %s", got)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "SUCCEEDED" {
		t.Errorf("the effect stays in the ledger: %s", got)
	}
}

// Nothing is running: the person is told so, and nothing is created.
func TestAbandoningWhenNothingIsRunningSaysSo(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	c.say("Forget it", "nothing to stop")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands: there was nothing to command", n)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("a finished goal is not reopened or abandoned: %s", got)
	}
}

// The goal was achieved while the person was still asking to stop: the command is rejected, the
// result is reported as it is, and the person is also told it was too late.
func TestAnAbandonmentThatComesTooLateIsRejected(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	a := w.start(w.engine("engine-A", crashAt("r/", false))) // the goal is achieved, the report is not sent
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Fatalf("goal status %s", got)
	}

	c.send("Forget it")
	w.start(w.engine("engine-B", engine.Hooks{}))
	c.hear("Done:")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands`); got != "REJECTED/ALREADY_DONE" {
		t.Errorf("command %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("the goal stays achieved: %s", got)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations", n)
	}
}

// A run that is still being planned can be abandoned too: there is no goal yet.
func TestAbandoningWhilePlanningNeedsNoGoal(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	a := w.start(w.engine("engine-A", crashAt("m1", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)

	c.send("Forget it")
	w.start(w.engine("engine-B", engine.Hooks{}))
	c.hear("Stopped")
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("%d goals", n)
	}
	if got := w.model.Calls(); got != 0 {
		t.Errorf("the model was asked %d times after the person stopped it", got)
	}
}

// A message that is delivered twice is one command.
func TestAnAbandonmentThatIsDeliveredTwiceIsOneCommand(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)

	app := pgtest.OpenDB(t, w.sch.App, 2)
	req := engine.AbandonRequest{
		AccountID: "acct_1", ConversationID: w.str(`SELECT conversation_id FROM robotelos_engine_runs`),
		TriggerEventID: "evt_forget", Reason: "never mind", By: w.starter(),
	}
	first, err := engine.RequestAbandon(context.Background(), app, req)
	if err != nil || !first.Created {
		t.Fatalf("%+v %v", first, err)
	}
	second, err := engine.RequestAbandon(context.Background(), app, req)
	if err != nil || second.Created || second.CommandID != first.CommandID || second.RunID != first.RunID {
		t.Errorf("the same message names the same command: %+v %v", second, err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 1 {
		t.Errorf("%d commands, want 1", n)
	}
}

// The person drops a question that was open: no run is involved, and the question lapses.
func TestAbandoningAnOpenQuestionClosesIt(t *testing.T) {
	w := cancelWorld(t, AskForTime)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	c.say("Forget it", "Stopped")
	if w.waits("CANCELLED") != 1 || w.waits("OPEN") != 0 {
		t.Errorf("cancelled %d open %d", w.waits("CANCELLED"), w.waits("OPEN"))
	}
}

// holdingRestaurant makes the effect and then does not come back until it is released, as a
// provider whose answer is lost on the way.
type holdingRestaurant struct {
	*Restaurant
	release chan struct{}
	once    sync.Once
	entered atomic.Bool
	// hideEvidence makes Lookup say it knows nothing until the call has come back.
	hideEvidence bool
	returned     atomic.Bool
	// ignoreCancel makes the call deaf to the end of its context, as a provider that is stuck is.
	ignoreCancel bool
}

// Lookup implements engine.Provider.
func (h *holdingRestaurant) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	if h.hideEvidence && !h.returned.Load() {
		return nil, false, nil
	}
	return h.Restaurant.Lookup(ctx, c)
}

func (h *holdingRestaurant) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	res, err := h.Restaurant.Invoke(ctx, c)
	h.entered.Store(true)
	if h.ignoreCancel {
		<-h.release
	} else {
		select {
		case <-h.release:
		case <-ctx.Done():
			// A real provider whose call is ended answers with the reason, not with the result.
			h.returned.Store(true)
			return nil, ctx.Err()
		}
	}
	h.returned.Store(true)
	return res, err
}

func (h *holdingRestaurant) Entered() bool { return h.entered.Load() }
func (h *holdingRestaurant) Release()      { h.once.Do(func() { close(h.release) }) }

// The provider cannot say whether the effect happened (no evidence) while the run is being
// stopped: nothing is guessed, the run pauses. When the late result then arrives it goes into the
// ledger, changes no fact of the goal, and lets the run finish: the person is told, once, that
// the effect stayed.
func TestALateResultAfterAnAbandonmentIsLedgeredAndEndsTheRun(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	hold := &holdingRestaurant{Restaurant: w.rest, release: make(chan struct{}), hideEvidence: true, ignoreCancel: true}
	t.Cleanup(hold.Release)
	w.providers = map[string]engine.Provider{"restaurant.reserve": hold}
	w.start(w.engine("engine-A", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.eventually("the provider to be inside the call", func() bool { return hold.Entered() })

	c.send("Forget it")
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to pause: there is no evidence", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_facts WHERE scope_kind = 'goal'`); n != 0 {
		t.Fatalf("no fact before the late result: %d", n)
	}

	hold.Release() // the late result comes
	said := c.hear("Stopped")
	if !strings.Contains(said[len(said)-1], "Already done") {
		t.Errorf("the person must be told the effect stayed: %q", said)
	}
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_facts WHERE scope_kind = 'goal'`); n != 0 {
		t.Errorf("a late result is not a fact of an abandoned goal: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_things WHERE type = 'reservation'`); n != 1 {
		t.Errorf("%d things, want the table: it is booked although the goal was given up", n)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "SUCCEEDED" {
		t.Errorf("the effect is in the ledger: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s", got)
	}
	if n, inv := w.rest.Counts(); n != 1 || inv != 1 {
		t.Errorf("one effect, no repeat: %d %d", n, inv)
	}
}

// A single process that is inside a slow call hears the person say stop: it ends the call, applies
// the command and tells the truth, without another process taking the run over and without
// waiting for the call to come back by itself.
func TestAnAbandonmentInterruptsACallThatIsInFlight(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	hold := &holdingRestaurant{Restaurant: w.rest, release: make(chan struct{})}
	t.Cleanup(hold.Release) // never released by the test: only the cancellation of the call ends it
	w.providers = map[string]engine.Provider{"restaurant.reserve": hold}
	w.start(w.engine("engine-A", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.eventually("the provider to be inside the call", func() bool { return hold.Entered() })

	c.send("Forget it")
	said := c.hear("Stopped")
	if !strings.Contains(said[len(said)-1], "Already done") {
		t.Errorf("the effect had been made when the call was ended, so the person is told: %q", said)
	}
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if e := w.count(`SELECT epoch FROM robotelos_engine_runs`); e != 1 {
		t.Errorf("epoch %d: the same process stopped its own call, nobody took the run over", e)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s", got)
	}
	if n, inv := w.rest.Counts(); n != 1 || inv != 1 {
		t.Errorf("the effect happened once and was not repeated: %d %d", n, inv)
	}
}

// A step that only waits has no effect in the world. Stopping it needs no evidence and no
// pause: it is cancelled, the goal is abandoned, and the person is told that nothing was done.
func TestAbandoningAStepThatOnlyWaitsLeavesNothingToSettle(t *testing.T) {
	w := plannerWorld(t, HoldAnswer)
	w.interp.On("Wait thirty seconds", InterpretWork).On("Forget it", InterpretCancel)
	// The calendar's capabilities play no part here; without them the catalog stays under taskplanner.SelectionThreshold, so that the
	// scripted planner answers in one call.
	defs := slices.DeleteFunc(capabilities.RegistryWithTest().List(), func(d taskplanner.CapabilityDef) bool {
		return d.ID == capabilities.CalendarBusy || d.ID == capabilities.AppointmentRecord
	})
	catalog, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	w.catalog = catalog
	w.providers = map[string]engine.Provider{capabilities.TestHold: capabilities.Hold{}}
	w.start(w.engine("engine-A", engine.Hooks{}))
	c := w.converse()
	c.say("Wait thirty seconds", "On it")
	w.eventually("the wait to be in flight", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%' AND state = 'DISPATCHING'`) == 1
	})

	c.send("Forget it")
	said := c.hear("Stopped")
	if strings.Contains(said[len(said)-1], "Already done") {
		t.Errorf("nothing was done: %q", said)
	}
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "CANCELLED" {
		t.Errorf("the wait is %s, want CANCELLED", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`); n != 0 {
		t.Errorf("a step without an effect never makes a person decide: %d paused", n)
	}
}
