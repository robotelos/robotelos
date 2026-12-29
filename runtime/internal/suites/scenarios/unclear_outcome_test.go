//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// An outcome that stays unclear (robotelos/robotelos#1051): the provider is asked less often the longer it lasts, and the person hears
// once that the request is not confirmed yet. Nothing is booked a second time.

const notConfirmed = "not confirmed yet"

// unreachable books and loses the answer; while down it cannot be asked for evidence either.
type unreachable struct {
	*Restaurant
	down           atomic.Bool
	lookups, calls atomic.Int32
}

func (u *unreachable) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	u.calls.Add(1)
	if _, err := u.Restaurant.Invoke(ctx, c); err != nil {
		return nil, err
	}
	return nil, errors.New("the answer was lost")
}

func (u *unreachable) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	u.lookups.Add(1)
	if u.down.Load() {
		return nil, false, errors.New("the provider cannot be reached")
	}
	return u.Restaurant.Lookup(ctx, c)
}

func unclearWorld(t *testing.T, down bool) (*world, *unreachable, *talk) {
	t.Helper()
	w := plannerWorld(t, TableForTwoOrThree)
	w.interp.On(askTable, InterpretWork)
	u := &unreachable{Restaurant: w.rest}
	u.down.Store(down)
	w.providers = map[string]engine.Provider{"restaurant.reserve": u, "taxi.book": w.taxi}
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(askTable)
	return w, u, c
}

func toldUnclear(said []string) int {
	n := 0
	for _, s := range said {
		if strings.Contains(s, notConfirmed) {
			n++
		}
	}
	return n
}

func TestAnUnclearOutcomeIsToldOnceAndAskedForLessAndLess(t *testing.T) {
	w, u, c := unclearWorld(t, true)
	w.narr.FailFor(narrator.KindWorkRequested) // the fixed sentence tells it, so it does not hang on the model
	w.eventually("the provider to be asked", func() bool { return u.lookups.Load() >= 1 })
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/requested/%'`); n != 0 {
		t.Errorf("the person was told at once: %d", n)
	}
	w.timePasses(10 * time.Minute)
	c.hear(notConfirmed)
	w.eventually("the run to sleep for minutes", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING' AND lease_until IS NULL AND wake_at > now() + interval '2 minutes'`) == 1
	})
	before := u.lookups.Load()
	time.Sleep(3 * time.Second)
	if n := u.lookups.Load(); n != before {
		t.Errorf("%d lookups in three seconds after ten minutes, want none", n-before)
	}
	w.timePasses(10 * time.Minute)
	w.eventually("another lookup", func() bool { return u.lookups.Load() > before })
	u.down.Store(false)
	w.timePasses(10 * time.Minute)
	said := c.hear("Done:")
	if n := toldUnclear(said); n != 0 {
		t.Errorf("told %d more times that it is not confirmed, want once in all: %q", n, said)
	}
	if n, _ := w.rest.Counts(); n != 1 || u.calls.Load() != 1 {
		t.Errorf("%d tables in %d calls, want 1 in 1", n, u.calls.Load())
	}
}

func TestALostAnswerThatIsFoundAtOnceSaysNothingAboutIt(t *testing.T) {
	_, _, c := unclearWorld(t, false)
	if said := c.hear("Done:"); toldUnclear(said) != 0 {
		t.Errorf("a passing fault was told: %q", said)
	}
}

// The person stops the work while its outcome is unclear and the provider is away. Running work is asked for until the provider answers,
// with one word in between; what was found then is told with the stop.
func TestAStopWhileTheProviderIsAwayTellsWhatWasDoneOnceItIsKnown(t *testing.T) {
	w, u, c := unclearWorld(t, true)
	w.interp.On("Forget it", InterpretCancel)
	w.eventually("the provider to be asked", func() bool { return u.lookups.Load() >= 1 })
	c.send("Forget it")
	w.eventually("the stop to be applied", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ABANDON' AND status = 'APPLIED'`) == 1
	})
	before := u.lookups.Load()
	w.timePasses(10 * time.Minute)
	w.eventually("the person to be told that it is open, and another lookup", func() bool {
		return u.lookups.Load() > before && w.str(`SELECT coalesce(max(state), '') FROM robotelos_engine_operations WHERE op_key LIKE 'r/requested/%'`) == "SUCCEEDED"
	})
	u.down.Store(false)
	w.timePasses(10 * time.Minute)
	said := c.hear("Stopped")
	if !strings.Contains(said[len(said)-1], "Already done") {
		t.Errorf("the table that was booked is not told: %q", said)
	}
	if n, _ := w.rest.Counts(); n != 1 || u.calls.Load() != 1 {
		t.Errorf("%d tables in %d calls, want 1 in 1", n, u.calls.Load())
	}
}

// Work that was paused already is not kept waiting for a provider that is away: the stop is told, with what may have happened.
func TestAStopOfPausedWorkDoesNotWaitForAProviderThatIsAway(t *testing.T) {
	w, _, c := unclearWorld(t, true)
	w.interp.On("Forget it", InterpretCancel)
	w.eventually("the run to wait for the next lookup", func() bool {
		w.exec(`UPDATE robotelos_engine_runs SET status = 'PAUSED', pause_reason = 'for an operator', wake_at = NULL
		         WHERE status = 'RUNNING' AND lease_until IS NULL AND EXISTS (SELECT 1 FROM robotelos_engine_operations WHERE state = 'UNKNOWN')`)
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	c.send("Forget it")
	w.eventually("the stop to be applied", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ABANDON' AND status = 'APPLIED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/abandon/%'`); n != 0 {
		t.Error("the stop was told before the provider had a few minutes to answer")
	}
	w.timePasses(10 * time.Minute)
	said := c.hear("Stopped")
	if !strings.Contains(said[len(said)-1], "May have been done") {
		t.Errorf("the table that may be booked is not told: %q", said)
	}
	w.eventually("the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
}

// deaf loses every answer and has no evidence of anything, as a source that is only read.
type deaf struct{ calls atomic.Int32 }

func (d *deaf) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	d.calls.Add(1)
	return nil, errors.New("the source is down")
}

func (d *deaf) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func TestACallThatMayBeRepeatedIsNotRepeatedWithoutAPause(t *testing.T) {
	w := plannerWorld(t, TableForTwoOrThree)
	w.interp.On(askTable, InterpretWork)
	d := &deaf{}
	w.providers = map[string]engine.Provider{"restaurant.reserve": d, "taxi.book": w.taxi}
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(askTable)
	w.eventually("the source to be called", func() bool { return d.calls.Load() >= 1 })
	time.Sleep(3 * time.Second)
	if n := d.calls.Load(); n > 5 {
		t.Errorf("the source was called %d times in three seconds", n)
	}
	w.timePasses(10 * time.Minute)
	c.hear(notConfirmed)
}
