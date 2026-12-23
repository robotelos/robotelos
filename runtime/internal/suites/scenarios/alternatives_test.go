//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// TableForTwoOrThree is a plan with two branches of one set: a table for two, and if that is
// refused, one for three. Whichever works is the table.
const TableForTwoOrThree = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for two or three at 19:00"},
  "steps":[{"key":"try_two","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
           {"key":"try_three","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":3}}],
  "alternatives":[{"key":"table","branches":["try_two","try_three"]}]}`

const askTable = "Book a table for two or three at 19:00"

// pickyRestaurant answers by the size of the party: what refuses says "no" and nothing has
// happened; what fails says nothing about whether it happened; the rest goes to the restaurant.
type pickyRestaurant struct {
	*Restaurant
	refuse, fail map[int]bool
	mu           sync.Mutex
	asked        map[int]int
}

func (p *pickyRestaurant) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		PartySize int `json:"party_size"`
	}
	_ = json.Unmarshal(c.Input, &in)
	p.mu.Lock()
	if p.asked == nil {
		p.asked = map[int]int{}
	}
	p.asked[in.PartySize]++
	p.mu.Unlock()
	switch {
	case p.refuse[in.PartySize]:
		return nil, fmt.Errorf("no table for %d: %w", in.PartySize, engine.ErrRefused)
	case p.fail[in.PartySize]:
		return nil, errors.New("the connection broke")
	}
	return p.Restaurant.Invoke(ctx, c)
}

func (p *pickyRestaurant) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	return p.Restaurant.Lookup(ctx, c)
}

func (p *pickyRestaurant) askedFor(size int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[size]
}

func tableWorld(t *testing.T, picky func(*Restaurant) *pickyRestaurant) (*world, *pickyRestaurant, *obstest.Observer) {
	t.Helper()
	o := obstest.New(t)
	w := plannerWorld(t, TableForTwoOrThree)
	w.interp.On(askTable, InterpretWork)
	pk := picky(w.rest)
	w.providers = map[string]engine.Provider{"restaurant.reserve": pk, "taxi.book": w.taxi}
	w.telemetry = o.Providers
	return w, pk, o
}

// A refusal means that nothing happened, so the next branch is tried: the table for three is
// booked, the goal is achieved on the set's fact, and the table for two was never made.
func TestARefusedBranchHandsOverToTheNextAndTheGoalIsAchieved(t *testing.T) {
	w, pk, o := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true}}
	})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})

	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal status %s, want ACHIEVED", got)
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'table.status'`); got != `"confirmed"` {
		t.Errorf("the branch wrote its fact under the name of the set: table.status = %s", got)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables took effect, want exactly 1", n)
	}
	if pk.askedFor(2) != 1 || pk.askedFor(3) != 1 {
		t.Errorf("each branch was asked once: two %d, three %d", pk.askedFor(2), pk.askedFor(3))
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_two'`); got != "FAILED" {
		t.Errorf("the refused branch is FAILED in the ledger: %s", got)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_three'`); got != "SUCCEEDED" {
		t.Errorf("the branch that worked is SUCCEEDED: %s", got)
	}

	if n := o.Count("robotelos.engine.fallbacks", "robotelos.capability", "restaurant.reserve"); n != 1 {
		t.Errorf("one fallback was taken: %d", n)
	}
	w.eventually("the event of the fallback", func() bool {
		for _, s := range o.SpansNamed("robotelos.run.process") {
			if hasEvent(s, "robotelos.fallback.taken") {
				return true
			}
		}
		return false
	})
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("an attribute of a metric is not on the list: %v", bad)
	}
	if leaks := o.Leaks("Book a table", "table for two"); len(leaks) != 0 {
		t.Errorf("what a person said is in the telemetry: %v", leaks)
	}
}

// When every branch is refused the run stops where it is, with nothing booked and the goal still
// open: it does not pretend, and it does not try anything the plan did not name.
func TestARunWhoseBranchesAreAllRefusedPausesWithNothingBooked(t *testing.T) {
	w, pk, o := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true, 3: true}}
	})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if n, _ := w.rest.Counts(); n != 0 {
		t.Errorf("%d tables took effect, want none", n)
	}
	if pk.askedFor(2) != 1 || pk.askedFor(3) != 1 {
		t.Errorf("each branch was asked once: two %d, three %d", pk.askedFor(2), pk.askedFor(3))
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got == "ACHIEVED" {
		t.Error("the goal must not be achieved")
	}
	if n := o.Count("robotelos.engine.fallbacks", "robotelos.capability", "restaurant.reserve"); n != 1 {
		t.Errorf("the second branch was a fallback, the end of the set was not: %d", n)
	}
}

// What is not known is never a refusal: a branch whose outcome is unknown must not make the next
// one start, because the first table may exist. The next branch is not asked.
func TestAnUnknownOutcomeNeverHandsOverToTheNextBranch(t *testing.T) {
	w, pk, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, fail: map[int]bool{2: true}}
	})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the first branch to be asked", func() bool { return pk.askedFor(2) >= 1 })
	time.Sleep(1500 * time.Millisecond) // long enough for a wrong hand-over to show
	if pk.askedFor(3) != 0 {
		t.Errorf("the table for three was asked for %d times while the first outcome was unknown", pk.askedFor(3))
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`); n != 0 {
		t.Errorf("the run must not complete: %d", n)
	}
}
