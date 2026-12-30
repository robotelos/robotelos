//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// R3 (epic #592, M7): a run whose next step kills the engine that carries it out is quarantined after DefaultMaxCrashes engines in a row
// died on it, and the other runs of the fleet go on. A crash is a hook returning engine.ErrCrash: the engine stops at once and leaves
// its lease to run out, as a process that dies does.

// poisoned is the price watch with its step named "poison", so that a hook can tell its Operations from those of a healthy watch.
func poisoned(horizon string) string {
	return strings.Replace(
		strings.Replace(priceWatch(horizon), `"key":"watch"`, `"key":"poison"`, 1),
		"Tell me when the camera costs less than 800", "Tell me when the lens costs less than 800", 1)
}

// fleet keeps one engine running: when the engine dies, a new one takes its place, as an orchestrator restarts a process. It counts the
// deaths.
type fleet struct {
	deaths atomic.Int32
	stop   chan struct{}
	done   sync.WaitGroup
}

func (w *world) fleet(hooks engine.Hooks) *fleet {
	f := &fleet{stop: make(chan struct{})}
	f.done.Add(1)
	go func() {
		defer f.done.Done()
		for i := 1; ; i++ {
			select {
			case <-f.stop:
				return
			default:
			}
			err := <-w.start(w.engine(fmt.Sprintf("engine-%d", i), hooks))
			if !errors.Is(err, engine.ErrCrash) {
				return
			}
			f.deaths.Add(1)
		}
	}()
	w.t.Cleanup(func() { close(f.stop) })
	return f
}

// crowd lets the one test person start goals as fast as a crowd of people does: the scenarios that stand for many people asking at once
// send every request as that person, and the rate of new goals per person (ADR 0065 decision 6) is not what they are about.
func (w *world) crowd() {
	w.agent.AdmissionsPerMinute = releaseadmit.MaxAdmissionsPerMinute
}

func (w *world) request(title, text string) {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", title)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := conv.Send(w.ctx, text); err != nil {
		w.t.Fatal(err)
	}
}

const lensRequest = "Tell me when the lens costs less than 800"

// R3: a run that kills every engine that takes it is quarantined after three deaths: it tells the person once and pauses, its goal stays
// open, and a healthy run beside it reaches its goal on the same engines.
func TestR3_ARunThatKillsEveryEngineIsQuarantinedAndTheOthersGoOn(t *testing.T) {
	shop := &Source{Answers: prices(900, 900, 790)}
	w := newWorld(t, poisoned(inSeconds(60)), priceWatch(inSeconds(60)))
	w.catalog = watchCatalog(t)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": shop}
	w.interp.On(lensRequest, InterpretWork)
	w.interp.On("Tell me when the camera costs less than 800", InterpretWork)
	// The answer of the read kills the engine before it is recorded, at every try: the poison is in what the source says.
	f := w.fleet(engine.Hooks{AfterDispatch: func(key string) error {
		if strings.Contains(key, "/poison#") {
			return engine.ErrCrash
		}
		return nil
	}})
	w.request("Lens", lensRequest)
	w.eventually("the poisoned run to be planned", func() bool { return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE plan IS NOT NULL`) == 1 })
	w.request("Camera", "Tell me when the camera costs less than 800")

	w.eventually("the poisoned run to be quarantined", func() bool {
		return w.str(`SELECT (SELECT pause_reason FROM robotelos_engine_runs r JOIN robotelos_goals g USING (goal_id) WHERE g.objective LIKE '%lens%')`) != ""
	})
	w.eventually("the healthy goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED' AND objective LIKE '%camera%'`) == 1
	})
	if got := f.deaths.Load(); got != engine.DefaultMaxCrashes {
		t.Errorf("%d engines died, want %d: the run was not quarantined after the deaths it may cause", got, engine.DefaultMaxCrashes)
	}
	if got := w.str(`SELECT status FROM robotelos_goals WHERE objective LIKE '%lens%'`); got != "ACTIVE" {
		t.Errorf("the goal of the quarantined run is %s, want ACTIVE: it is paused, not given up", got)
	}
	if got := w.str(`SELECT r.status FROM robotelos_engine_runs r JOIN robotelos_goals g USING (goal_id) WHERE g.objective LIKE '%lens%'`); got != "PAUSED" {
		t.Errorf("the quarantined run is %s, want PAUSED", got)
	}
	if got := w.count(`SELECT crash_streak FROM robotelos_engine_runs r JOIN robotelos_goals g USING (goal_id) WHERE g.objective LIKE '%lens%'`); got != 0 {
		t.Errorf("the count of deaths is %d after the run was paused and given back, want 0", got)
	}
	if got := w.saidTimes(nil, "working on it kept failing on my side"); got != 1 {
		t.Errorf("the person was told %d times, want once", got)
	}
	if got := w.reads("shop.price.get"); got < 3 {
		t.Errorf("the healthy watch made %d readings, want at least 3", got)
	}
}

// R3: deaths that clean claims separate do not add up. Every other reading of the watch kills the engine once; an engine after it reads
// and gives the run back, so the count never reaches the limit, and the goal is achieved.
func TestR3_DeathsSeparatedByCleanClaimsDoNotAddUp(t *testing.T) {
	shop := &Source{Answers: prices(900, 900, 900, 900, 900, 790)}
	w := watchWorld(t, priceWatch(inSeconds(60)), shop)
	var mu sync.Mutex
	died := map[string]bool{}
	f := w.fleet(engine.Hooks{AfterIntent: func(key string) error {
		mu.Lock()
		defer mu.Unlock()
		// Cycles 1, 3 and 5 kill the first engine that tries them, once each.
		for _, c := range []string{"#1", "#3", "#5"} {
			if strings.HasSuffix(key, c) && strings.Contains(key, "/watch") && !died[key] {
				died[key] = true
				return engine.ErrCrash
			}
		}
		return nil
	}})
	w.request("Camera", "Tell me when the camera costs less than 800")
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT (SELECT status FROM robotelos_goals)`) == "ACHIEVED" })
	if got := f.deaths.Load(); got != 3 {
		t.Errorf("%d engines died, want 3: the hook did not kill as scripted", got)
	}
	if got := w.saidTimes(nil, "working on it kept failing on my side"); got != 0 {
		t.Errorf("the person was told of a quarantine %d times, want never", got)
	}
}

// R3: a run that kills the engines even while it is quarantined (its report kills them too) is parked: from twice the limit no engine
// takes it any more, and it waits for an operator, who resets the count to let it go on. A report that kills the engine cannot be
// scripted (a report in doubt is looked up, not sent again), so the count is set as such deaths would leave it.
func TestR3_ARunThatKillsEvenItsQuarantineIsParkedUntilAnOperatorResetsIt(t *testing.T) {
	shop := &Source{Answers: prices(900, 790)}
	w := watchWorld(t, slowly(priceWatch(inSeconds(60)), 2), shop)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.request("Camera", "Tell me when the camera costs less than 800")
	w.eventually("the first reading", func() bool { return shop.Reads() == 1 })
	park := 2 * engine.DefaultMaxCrashes
	w.eventually("the run to be parked between two readings", func() bool {
		res, err := w.admin.Exec(`UPDATE robotelos_engine_runs SET crash_streak = $1 WHERE lease_until IS NULL AND status = 'RUNNING'`, park)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := res.RowsAffected()
		return n == 1
	})
	epoch := w.count(`SELECT epoch FROM robotelos_engine_runs`)
	time.Sleep(3 * time.Second) // past the next reading
	if got := w.count(`SELECT epoch FROM robotelos_engine_runs`); got != epoch {
		t.Fatalf("the parked run was claimed again (epoch %d, then %d)", epoch, got)
	}
	if shop.Reads() != 1 {
		t.Fatalf("%d readings while the run was parked, want 1", shop.Reads())
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_engine_runs SET crash_streak = 0`); err != nil {
		t.Fatal(err)
	}
	w.eventually("the goal to be achieved after the reset", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "ACHIEVED" })
}
