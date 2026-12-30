//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// M8 (epic #592): failover in the middle of a cycle (R4) and a soak of many watches with engines that die at random. The claims: no
// effect is sent twice, no cycle is lost or numbered twice, and the rows of a watch do not grow with its cycles.

// watchThenReserve watches the price and books the table when it is below 800: a read that repeats, then an effect that must happen once.
func watchThenReserve(horizon string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Book the table when the camera costs less than 800",
	  "successCriteria":[{"key":"reserved","fact":"reservation.status","op":"equals","value":"confirmed"}]},
	  "steps":[{"key":"watch","capability":"shop.price.get","input":{"product":"camera"},"dependsOn":[],"produces":{"price.now":"price"},
	    "watch":{"everySeconds":1,"until":"` + horizon + `","field":"price","op":"lt","value":800}},
	   {"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","party_size":2,"time":"19:00"},"dependsOn":["watch"],
	    "produces":{"reservation.status":"status","reservation.id":"reservation_id"}}]}`
}

const reserveRequest = "Book the table when the camera costs less than 800"

// checkCycles fails when the cycles of the watch in the ledger are not 1..n without a gap. With compacted, one jump is allowed right after
// the first reading that is left (the baseline that compaction keeps); the tail after it must have no gap.
func (w *world) checkCycles(run string, compacted bool) int {
	w.t.Helper()
	rows, err := w.admin.Query(`SELECT split_part(op_key, '#', 2)::int FROM robotelos_engine_operations
		WHERE run_id = $1 AND capability = 'shop.price.get' ORDER BY 1`, run)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	prev, i := 0, 0
	for rows.Next() {
		var c int
		if err := rows.Scan(&c); err != nil {
			w.t.Fatal(err)
		}
		i++
		switch {
		case i == 1 && !compacted && c != 1:
			w.t.Errorf("run %s: the first cycle is %d", run, c)
		case i == 2 && compacted: // the tail starts wherever compaction left it
		case i > 1 && c != prev+1:
			w.t.Errorf("run %s: cycle %d follows %d", run, c, prev)
		}
		prev = c
	}
	return prev
}

// R4: the engine dies in the middle of a cycle, at one of two points: after the reading's intent, or after the source answered and
// before the answer was recorded, and at the same point of the booking. (A death inside the park is one transaction and is not scripted.) Another engine goes on each time. The table is booked once, every cycle has one
// reading, and the source is read at most once more per death than there are cycles.
func TestR4_FailoverInTheMiddleOfACycleSendsNothingTwice(t *testing.T) {
	for _, point := range []string{"intent", "dispatch"} {
		t.Run(point, func(t *testing.T) {
			shop := &Source{Answers: prices(900, 900, 900, 790)}
			w := watchWorld(t, watchThenReserve(inSeconds(60)), shop)
			w.interp.On(reserveRequest, InterpretWork)
			var mu sync.Mutex
			died := map[string]bool{}
			kill := func(key string) error {
				mu.Lock()
				defer mu.Unlock()
				// The second reading and the booking each kill the engine once.
				if (strings.HasSuffix(key, "/watch#2") || strings.HasSuffix(key, "/reserve")) && !died[key] {
					died[key] = true
					return engine.ErrCrash
				}
				return nil
			}
			hooks := engine.Hooks{AfterIntent: kill}
			if point == "dispatch" {
				hooks = engine.Hooks{AfterDispatch: kill}
			}
			f := w.fleet(hooks)
			w.request("Table", reserveRequest)
			w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT (SELECT status FROM robotelos_goals)`) == "ACHIEVED" })
			if got := f.deaths.Load(); got != 2 {
				t.Fatalf("%d engines died, want 2", got)
			}
			// On what was sent, not on the effect: the fake drops a repeated key, so only the calls show a second send. After a death
			// past the call, the booking is found by its key (Lookup) and not sent again.
			if n, calls := w.rest.Counts(); n != 1 || calls != 1 {
				t.Errorf("the table was booked %d times in %d calls, want once in one", n, calls)
			}
			// The shop says 790 at its fourth answer. A death after the intent leaves nothing sent, so the fourth cycle reads it. A death
			// after the source answered loses that answer: the cycle reads again (a retry-safe read may be sent twice), so the third cycle
			// gets the fourth answer. Either way every answer is read by exactly one cycle, except the one lost with the engine.
			last := w.checkCycles(w.str(`SELECT run_id FROM robotelos_engine_runs`), false)
			want := 4
			if point == "dispatch" {
				want = 3
			}
			if last != want || shop.Reads() != 4 {
				t.Errorf("the last cycle is %d after %d reads, want %d after 4: a cycle was lost or added", last, shop.Reads(), want)
			}
		})
	}
}

// Soak: twelve watches that book a table each, three engines at a time that die at random (one in fifteen calls), each watch reading
// about twenty times. Every table is booked once, every run ends, and the rows of a run do not grow with its cycles: the readings and
// timers of a watch stay a short tail.
func TestSoak_ManyWatchesAndRandomDeathsKeepTheirPromises(t *testing.T) {
	if testing.Short() {
		t.Skip("soak")
	}
	const people, cycles = 12, 25
	answers := make([]string, 0, cycles)
	for range cycles - 1 {
		answers = append(answers, `{"price": 900}`)
	}
	answers = append(answers, `{"price": 790}`)
	plans := make([]string, people)
	for i := range plans {
		plans[i] = watchThenReserve(inSeconds(120))
	}
	w := newWorld(t, plans...)
	w.crowd()
	w.catalog = watchCatalog(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	w.ctx = ctx
	shops := map[string]*Source{}
	var smu sync.Mutex
	// One source per run, by the run, so that every watch has its own twenty readings.
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": perRun(func(run string) engine.Provider {
		smu.Lock()
		defer smu.Unlock()
		if shops[run] == nil {
			shops[run] = &Source{Answers: answers}
		}
		return shops[run]
	})}
	w.interp.On(reserveRequest, InterpretWork)
	w.maxCrashes = 1000 // random deaths may hit one run three times in a row; the soak is about failover, R3 about quarantine
	var rmu sync.Mutex
	rng := rand.New(rand.NewPCG(592, 8))
	die := func(string) error {
		rmu.Lock()
		defer rmu.Unlock()
		if rng.IntN(15) == 0 {
			return engine.ErrCrash
		}
		return nil
	}
	fleets := []*fleet{w.fleet(engine.Hooks{AfterDispatch: die}), w.fleet(engine.Hooks{AfterIntent: die}), w.fleet(engine.Hooks{})}
	for i := range people {
		w.request(fmt.Sprintf("Table %d", i), reserveRequest)
	}
	maxReadings, maxTimers := 0, 0
	// Row counts of every table, taken twice in the middle of the watches: when every run is past its fifth cycle, and when every run is
	// past its fifteenth and none has finished. A table that grows with the cycles grows by about one row per run and cycle between the two.
	var early, late map[string]int
	var earlyCycle, lateCycle int
	minCycle := func() int {
		return w.count(`SELECT CASE WHEN count(*) < $1 THEN 0 ELSE min(c) END FROM (SELECT max(split_part(op_key, '#', 2)::int) c
			FROM robotelos_engine_operations WHERE capability = 'shop.price.get' GROUP BY run_id) x`, people)
	}
	deadline := time.Now().Add(150 * time.Second)
	for w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) < people {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d goals achieved after the soak", w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`), people)
		}
		maxReadings = max(maxReadings, w.count(`SELECT COALESCE(max(n), 0) FROM (SELECT count(*) n FROM robotelos_engine_operations WHERE capability = 'shop.price.get' GROUP BY run_id) x`))
		maxTimers = max(maxTimers, w.count(`SELECT COALESCE(max(n), 0) FROM (SELECT count(*) n FROM robotelos_engine_waits WHERE kind = 'TIMER' GROUP BY run_id) x`))
		if c := minCycle(); early == nil && c >= 5 {
			early, earlyCycle = w.tableRows(), c
		} else if late == nil && c >= 15 && w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`) == 0 {
			late, lateCycle = w.tableRows(), c
		}
		time.Sleep(200 * time.Millisecond)
	}
	if early == nil || late == nil {
		t.Fatal("the soak ended before both row counts were taken")
	}
	// About a fifth of a row per run and cycle, so that a table that grows every few cycles is caught too, and above what is in flight (a
	// reading and a timer per run may be on either side of a snapshot).
	passed := lateCycle - earlyCycle
	for table, n := range late {
		if grew := n - early[table]; grew > 2*people && float64(grew) >= 0.1*float64(people*passed) {
			t.Errorf("table %s grew by %d rows over %d cycles of %d watches: it grows with the cycles", table, grew, passed, people)
		}
	}
	deaths := 0
	for _, f := range fleets {
		deaths += int(f.deaths.Load())
	}
	t.Logf("%d engine deaths; at most %d readings and %d timers of one run in the ledger", deaths, maxReadings, maxTimers)
	if deaths == 0 {
		t.Error("no engine died: the soak tested no failover")
	}
	if n, _ := w.rest.Counts(); n != people {
		t.Errorf("%d tables booked for %d people", n, people)
	}
	// The baseline, the tail (3 + 1), a reading under way and one in doubt.
	if maxReadings > 7 {
		t.Errorf("a run held %d readings at once: the readings grow with the cycles", maxReadings)
	}
	if maxTimers > 2 {
		t.Errorf("a run held %d timer waits at once: the timers grow with the cycles", maxTimers)
	}
	for run, src := range shops {
		last := w.checkCycles(run, true)
		if src.Reads() < last {
			t.Errorf("run %s: %d reads for %d cycles: a cycle was recorded without a reading", run, src.Reads(), last)
		}
	}
	// A goal is achieved before its run has reported it: wait for the runs to end, or a run that an engine is still finishing after a
	// death would hold its streak until that engine gives the claim back.
	w.eventually("every run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING'`) == 0
	})
	// A run that is done keeps the streak of the engine that finished it and then died before it gave the claim back: release is what
	// resets the streak, and nothing claims a completed run again. That run was never held back, so only runs that are not done count.
	if q := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE (crash_streak > 0 AND status <> 'COMPLETED') OR status = 'PAUSED'`); q != 0 {
		t.Errorf("%d runs were quarantined or paused by random deaths", q)
	}
}

// perRun is a provider that hands each run to a provider of its own.
type perRun func(run string) engine.Provider

func (p perRun) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	return p(c.RunID).Invoke(ctx, c)
}

func (p perRun) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	return p(c.RunID).Lookup(ctx, c)
}

// tableRows counts the rows of every table of the schema.
func (w *world) tableRows() map[string]int {
	w.t.Helper()
	rows, err := w.admin.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`)
	if err != nil {
		w.t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			w.t.Fatal(err)
		}
		names = append(names, n)
	}
	_ = rows.Close()
	out := map[string]int{}
	for _, n := range names {
		out[n] = w.count(fmt.Sprintf(`SELECT count(*) FROM %q`, n))
	}
	return out
}
