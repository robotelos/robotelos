//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// Issue #46: a set of alternatives goes on to its next branch only after a refusal with evidence.

// evidenceRestaurantByParty answers with typed outcomes by the size of the party: refuse says
// NOT_APPLIED, unreadable says APPLIED with a result that is no object; both say the same when
// looked up. The rest goes to the restaurant.
type evidenceRestaurantByParty struct {
	*Restaurant
	refuse, unreadable map[int]bool
	mu                 sync.Mutex
	invoked, looked    map[int]int
}

func partyOf(c engine.Call) int {
	var in struct {
		PartySize int `json:"party_size"`
	}
	_ = json.Unmarshal(c.Input, &in)
	return in.PartySize
}

func (p *evidenceRestaurantByParty) countInvoked(size int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.invoked == nil {
		p.invoked = map[int]int{}
	}
	p.invoked[size]++
}

func (p *evidenceRestaurantByParty) countLooked(size int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.looked == nil {
		p.looked = map[int]int{}
	}
	p.looked[size]++
}

func (p *evidenceRestaurantByParty) seen(m map[int]int, size int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return m[size]
}

func (p *evidenceRestaurantByParty) canned(size int) (engine.ProviderOutcome, bool) {
	switch {
	case p.refuse[size]:
		return engine.ProviderOutcome{Status: engine.OutcomeNotApplied, Reason: "no table for that party size"}, true
	case p.unreadable[size]:
		return engine.ProviderOutcome{Status: engine.OutcomeApplied, Result: json.RawMessage(`["booked"]`), EvidenceReference: "res-1"}, true
	}
	return engine.ProviderOutcome{}, false
}

func (p *evidenceRestaurantByParty) InvokeOutcome(ctx context.Context, c engine.Call) (engine.ProviderOutcome, error) {
	size := partyOf(c)
	p.countInvoked(size)
	if o, ok := p.canned(size); ok {
		return o, nil
	}
	result, err := p.Restaurant.Invoke(ctx, c)
	if err != nil {
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: err.Error()}, err
	}
	return appliedRestaurantOutcome(result), nil
}

func (p *evidenceRestaurantByParty) LookupOutcome(ctx context.Context, c engine.Call) (engine.ProviderOutcome, bool, error) {
	size := partyOf(c)
	p.countLooked(size)
	if o, ok := p.canned(size); ok {
		return o, true, nil
	}
	result, found, err := p.Restaurant.Lookup(ctx, c)
	if err != nil || !found {
		return engine.ProviderOutcome{}, found, err
	}
	return appliedRestaurantOutcome(result), true, nil
}

func (p *evidenceRestaurantByParty) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	o, err := p.InvokeOutcome(ctx, c)
	return o.Result, err
}

func (p *evidenceRestaurantByParty) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	o, found, err := p.LookupOutcome(ctx, c)
	return o.Result, found, err
}

func evidenceTableWorld(t *testing.T, refuse, unreadable map[int]bool) (*world, *evidenceRestaurantByParty) {
	t.Helper()
	w := plannerWorld(t, TableForTwoOrThree)
	w.interp.On(askTable, InterpretWork)
	p := &evidenceRestaurantByParty{Restaurant: w.rest, refuse: refuse, unreadable: unreadable}
	w.providers = map[string]engine.Provider{"restaurant.reserve": p, "taxi.book": w.taxi}
	return w, p
}

// uncertainOfStop is the "uncertain" list of the first work.stopped fact the narrator was given.
func (w *world) uncertainOfStop() ([]map[string]any, bool) {
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind != narrator.KindWorkStopped {
				continue
			}
			raw, _ := json.Marshal(f.Data["uncertain"])
			var list []map[string]any
			_ = json.Unmarshal(raw, &list)
			return list, f.Data["uncertain"] != nil
		}
	}
	return nil, false
}

func (w *world) codeOf(step string) string {
	return w.str(`SELECT state || '/' || coalesce(outcome_code, '') FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/` + step + `'`)
}

func TestANotAppliedBranchHandsOverAndTheNextIsSentOnce(t *testing.T) {
	w, p := evidenceTableWorld(t, map[int]bool{2: true}, nil)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.codeOf("try_two"); got != "FAILED/NOT_APPLIED" {
		t.Errorf("the refusal is kept with its evidence: %s", got)
	}
	if p.seen(p.invoked, 2) != 1 || p.seen(p.invoked, 3) != 1 {
		t.Errorf("each branch was sent once: two %d, three %d", p.seen(p.invoked, 2), p.seen(p.invoked, 3))
	}
}

func TestAnUnreadableAppliedResultStopsTheRunUncertainAndSendsNothingMore(t *testing.T) {
	w, p := evidenceTableWorld(t, nil, map[int]bool{2: true})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	checkUncertainStop(t, w, p)
	if n := p.seen(p.looked, 2); n != 0 {
		t.Errorf("an unreadable result is not looked up again: %d", n)
	}
}

func checkUncertainStop(t *testing.T, w *world, p *evidenceRestaurantByParty) {
	t.Helper()
	if got := w.codeOf("try_two"); got != "UNKNOWN/RESULT_UNREADABLE" {
		t.Errorf("the result that cannot be read is uncertain, not failed: %s", got)
	}
	if got := w.str(`SELECT coalesce(result_digest, 'null') FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_two'`); got != "null" {
		t.Errorf("no digest of a result that was not read: %s", got)
	}
	if p.seen(p.invoked, 2) != 1 || p.seen(p.invoked, 3) != 0 {
		t.Errorf("nothing more was sent: two %d, three %d", p.seen(p.invoked, 2), p.seen(p.invoked, 3))
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = 'r/stop/uncertain'`); n != 1 {
		t.Errorf("the run stopped as uncertain: %d", n)
	}
	if got := w.revisableOf(); got != "false" {
		t.Errorf("a run with an outcome in doubt is not revisable: %s", got)
	}
	// Its change is not taken (robotelos/robotelos#293): the agent turns ErrNothingToChange into new work.
	if err := w.amend("Then 20:00", "evt_eight_unknown"); !errors.Is(err, engine.ErrNothingToChange) {
		t.Errorf("a run with an outcome in doubt cannot be changed: %v", err)
	}
	w.eventually("the stop report", func() bool { _, ok := w.uncertainOfStop(); return ok })
	if list, _ := w.uncertainOfStop(); len(list) != 1 {
		t.Errorf("the report names one uncertain effect: %v", list)
	}
}

func TestACrashBeforeANotAppliedIsRecordedIsSettledByLookupAndHandsOver(t *testing.T) {
	w, p := evidenceTableWorld(t, map[int]bool{2: true}, nil)
	a := w.start(w.engine("engine-A", crashAt("c/", true)))
	w.ask(askTable, "On it")
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.codeOf("try_two"); got != "FAILED/NOT_APPLIED" {
		t.Errorf("the lookup keeps the evidence: %s", got)
	}
	if p.seen(p.invoked, 2) != 1 || p.seen(p.looked, 2) != 1 || p.seen(p.invoked, 3) != 1 {
		t.Errorf("two sent once and looked up once, three sent once: %d %d %d", p.seen(p.invoked, 2), p.seen(p.looked, 2), p.seen(p.invoked, 3))
	}
}

func TestACrashBeforeAnUnreadableResultIsRecordedStopsUncertainAfterTheLookup(t *testing.T) {
	w, p := evidenceTableWorld(t, nil, map[int]bool{2: true})
	a := w.start(w.engine("engine-A", crashAt("c/", true)))
	w.ask(askTable, "On it")
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	checkUncertainStop(t, w, p)
	if n := p.seen(p.looked, 2); n != 1 {
		t.Errorf("looked up once, then not again: %d", n)
	}
}

func TestAFailureWithoutEvidenceDoesNotHandOver(t *testing.T) {
	w, _ := evidenceTableWorld(t, nil, nil)
	w.providers = map[string]engine.Provider{"taxi.book": w.taxi} // no provider: failed, and no refusal
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the first branch to fail without a code", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_two' AND state = 'FAILED' AND outcome_code IS NULL`) == 1
	})
	time.Sleep(1500 * time.Millisecond) // long enough for a wrong hand-over to show
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_three'`); n != 0 {
		t.Errorf("a failure without evidence handed over to the next branch")
	}
}

func TestALapsedApprovalEndsTheSetAndAsksNothingElse(t *testing.T) {
	w, _ := approvalWorld(t, TwoRides)
	w.approvalTTL = 400 * time.Millisecond
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 1 {
		t.Errorf("the second choice was not asked after the first lapsed: %d approvals", n)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("nothing was sent: %d", inv)
	}
}
