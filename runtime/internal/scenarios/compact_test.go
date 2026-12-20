//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// R7 (epic #592, M7): the readings of a long watch are compacted while it runs. The ledger keeps a short tail and the baseline; the
// watch still numbers its cycles on, still counts its streaks and still compares with its first reading.

// script answers a reading with the next of its answers; "refuse" refuses it. The last answer repeats.
type script struct {
	mu      sync.Mutex
	answers []string
	calls   int
}

func (s *script) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.answers[min(s.calls, len(s.answers)-1)]
	s.calls++
	if a == "refuse" {
		return nil, fmt.Errorf("the source is down: %w", engine.ErrRefused)
	}
	return json.RawMessage(a), nil
}

func (*script) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (s *script) Calls() int { s.mu.Lock(); defer s.mu.Unlock(); return s.calls }

func repeat(a string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = a
	}
	return out
}

func compactWorld(t *testing.T, plan string, src *script) *world {
	w := newWorld(t, plan)
	w.catalog = watchCatalog(t)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": src}
	w.interp.On("Tell me when the camera costs less than 800", InterpretWork)
	w.interp.On("Tell me when the camera price changes", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	return w
}

// readingKeys are the cycles of the watch that are in the ledger.
func (w *world) readingKeys() []int {
	rows, err := w.admin.Query(`SELECT split_part(op_key, '#', 2)::int FROM robotelos_engine_operations WHERE capability = 'shop.price.get' ORDER BY 1`)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []int
	for rows.Next() {
		var c int
		if err := rows.Scan(&c); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// R7: twelve readings, the condition holds at the twelfth. The ledger holds the baseline and the tail, and the last cycle is the twelfth:
// no cycle was numbered twice, and none was skipped.
func TestR7_ALongWatchKeepsItsTailAndItsCycleNumbers(t *testing.T) {
	src := &script{answers: append(repeat(`{"price": 900}`, 11), `{"price": 790}`)}
	w := compactWorld(t, priceWatch(inSeconds(60)), src)
	w.request("Camera", "Tell me when the camera costs less than 800")
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT (SELECT status FROM robotelos_goals)`) == "ACHIEVED" })
	keys := w.readingKeys()
	if src.Calls() != 12 || keys[len(keys)-1] != 12 {
		t.Fatalf("%d calls, cycles %v: want 12 readings and the twelfth the last", src.Calls(), keys)
	}
	// The baseline (1) and the tail of the readings a decision reads (maxObserveFailures 3, plus one), plus the cycle being read when the
	// run parked last.
	if len(keys) > 6 || keys[0] != 1 {
		t.Errorf("the ledger holds the cycles %v: want the baseline and a short tail", keys)
	}
}

// R7: "changed" compares with the first reading, which compaction keeps. The price flickers before it settles, and the change counts only
// when four readings in a row confirm it: if the baseline (900) were compacted away, the earliest reading left (950) would become the
// baseline and the settled price would never count as changed.
func TestR7_TheBaselineOfChangedSurvivesCompaction(t *testing.T) {
	p := func(v int) string { return fmt.Sprintf(`{"price": %d}`, v) }
	src := &script{answers: []string{p(900), p(950), p(900), p(950), p(900), p(950), p(950), p(950), p(950)}}
	w := compactWorld(t, priceWatchOp(inSeconds(60), `"field":"price","op":"changed","confirm":4`), src)
	w.request("Camera", "Tell me when the camera price changes")
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT (SELECT status FROM robotelos_goals)`) == "ACHIEVED" })
	if keys := w.readingKeys(); keys[0] != 1 || keys[1] == 2 || src.Calls() != 9 {
		t.Errorf("%d calls, cycles %v: want nine readings, the baseline kept and the readings after it compacted", src.Calls(), keys)
	}
}

// R7: three refusals in a row end the watch as unobservable, though the readings before them were compacted.
func TestR7_AFailureStreakIsCountedAfterCompaction(t *testing.T) {
	src := &script{answers: append(repeat(`{"price": 900}`, 7), "refuse", "refuse", "refuse")}
	w := compactWorld(t, priceWatch(inSeconds(60)), src)
	w.request("Camera", "Tell me when the camera costs less than 800")
	w.eventually("the watch to end", func() bool {
		return w.str(`SELECT (SELECT status FROM robotelos_engine_runs)`) == "PAUSED"
	})
	if src.Calls() != 10 {
		t.Errorf("%d calls, want 10: the streak was not counted as three", src.Calls())
	}
	if got := w.saidTimes(nil, "I stopped watching because I could not read it"); got != 1 {
		t.Errorf("the person was told %d times that the source could not be read, want once", got)
	}
}
