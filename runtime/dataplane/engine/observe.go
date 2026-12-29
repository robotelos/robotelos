// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// An observation is a step with a Watch (taskplanner.Watch): the engine calls the capability of the step once per period, each
// call its own Operation named <step>#<cycle>, until the condition holds on a result or the horizon passes. Everything the tree needs
// is derived from the ledger and the clock of the database: no timer lives in memory, so a restart, or another process, goes on
// where the run was. Between two calls the run is parked on a TIMER wait and costs nothing.

// maxObserveFailures is how many calls in a row may fail, or return what cannot be read, before the watch ends as unobservable. One
// failure is no reason to tell anybody; a watch that never sees anything must not look like a watch that saw nothing.
const maxObserveFailures = 3

// The reasons a watch ends without its condition.
const (
	watchExpired      = "watch_expired"      // the horizon passed
	watchUnobservable = "watch_unobservable" // the calls failed maxObserveFailures times in a row
	watchMissed       = "watch_missed"       // the time came and went while no engine could act, and the step says to skip
	watchFrozen       = "watch_frozen"       // the watched value was the same in FrozenAfter readings in a row
	watchUnanswered   = "unanswered"         // a request was not answered in time (later.go)
)

// observation is what the ledger and the clock say of the leaf of a watch.
type observation struct {
	Node    string
	Base    string           // the Operation key of the readings, without their cycle
	Outcome behavior.Outcome // empty: the next call is due
	Set     bool             // Outcome is meaningful
	Cycle   int              // the cycle of the next call when Set is false
	Due     time.Time        // when the run is to be woken, when it waits
	Waiting bool
	End     string // watchExpired or watchUnobservable, when the leaf failed
}

func cycleKey(base string, cycle int) string { return base + "#" + strconv.Itoa(cycle) }

// baseKey is the Operation key of the step that an Operation of a cycle belongs to.
func baseKey(opKey string) string {
	if i := strings.LastIndexByte(opKey, '#'); i > 0 {
		if _, err := strconv.Atoi(opKey[i+1:]); err == nil {
			return opKey[:i]
		}
	}
	return opKey
}

// lastCycleOp is the Operation of the latest cycle of the step whose Operation key is base.
func lastCycleOp(ops map[string]op, base string) (o op, cycle int, ok bool) {
	for k, c := range ops {
		if baseKey(k) != base || k == base {
			continue
		}
		n, _ := strconv.Atoi(k[strings.LastIndexByte(k, '#')+1:])
		if n > cycle {
			o, cycle, ok = c, n, true
		}
	}
	return o, cycle, ok
}

// observations derives the state of every watch leaf of the plan.
func observations(st *runState) map[string]observation {
	out := map[string]observation{}
	if st.Plan == nil {
		return out
	}
	for _, s := range st.Plan.Steps {
		node := "cap:" + s.Key
		if s.Watch != nil {
			out[node] = observe(st, node, s.Watch, opKeyFor(st.Plan, node))
			continue
		}
		// The watches that the engine derives: for a cancel refused too early (again.go), and for a request (later.go).
		key := st.current(opKeyFor(st.Plan, node))
		var ob observation
		if a, ok := st.Early[key]; ok {
			ob = observe(st, node, &a.watch, key+earlySuffix)
		} else if p, ok := st.Unanswered[key]; ok {
			ob = observe(st, node, &p.watch, key+readSuffix)
		} else {
			continue
		}
		if ob.End == watchExpired {
			ob.End = watchUnanswered
		}
		out[node] = ob
	}
	return out
}

func observe(st *runState, node string, w *taskplannerWatch, base string) observation {
	ob := observation{Node: node, Base: base}
	horizon, err := w.Horizon()
	if err != nil { // Validate refused it: a plan with a bad horizon is never stored
		return observation{Node: node, Set: true, Outcome: behavior.Failed, End: watchExpired}
	}
	if w.PureWait() {
		if !st.Now.Before(horizon) {
			if w.OnMiss == watchMissSkip && st.Now.Sub(horizon) > w.Late() {
				// The time came and went while nothing could act, and the step says that doing it now is not what was asked.
				ob.Set, ob.Outcome, ob.End = true, behavior.Failed, watchMissed
				return ob
			}
			ob.Set, ob.Outcome = true, behavior.Succeeded
			return ob
		}
		ob.Set, ob.Outcome, ob.Waiting, ob.Due = true, behavior.Started, true, horizon
		return ob
	}
	last, cycle, ok := lastCycleOp(st.Ops, base)
	if !ok {
		// The first call is made at once, except in the work of a standing slot: every slot of every person that is due at the same minute
		// would read at the same instant, so it is spread too (spread.go).
		if st.Request.Slot != nil {
			if due := st.CreatedAt.Add(spread(st.ID, 1, w.Every(), st.Jitter)); st.Now.Before(due) && due.Before(horizon) {
				ob.Set, ob.Outcome, ob.Waiting, ob.Due = true, behavior.Started, true, due
				return ob
			}
		}
		ob.Cycle = 1
		return ob
	}
	switch last.State {
	case steps.StateSucceeded:
		holds, err := w.Holds(last.Result, firstResult(st.Ops, base, w))
		if err == nil && holds && confirmed(st.Ops, base, cycle, w) {
			ob.Set, ob.Outcome = true, behavior.Succeeded
			return ob
		}
		if err == nil && frozen(st.Ops, base, cycle, w) {
			ob.Set, ob.Outcome, ob.End = true, behavior.Failed, watchFrozen
			return ob
		}
		if err != nil && failuresInARow(st.Ops, base, cycle, w) >= maxObserveFailures {
			ob.Set, ob.Outcome, ob.End = true, behavior.Failed, watchUnobservable
			return ob
		}
	case steps.StateFailed:
		if last.OutcomeCode == codeNotAllowed || last.OutcomeCode == codeCapabilityChanged || last.OutcomeCode == codeApprovalWithdrawn {
			// Refused at the moment it was to be sent (fire.go): not a failed read to be tried again, but the end of what may be done.
			ob.Set, ob.Outcome = true, behavior.Failed
			return ob
		}
		if failuresInARow(st.Ops, base, cycle, w) >= maxObserveFailures {
			ob.Set, ob.Outcome, ob.End = true, behavior.Failed, watchUnobservable
			return ob
		}
	default: // a call is under way, or its outcome is not known: the engine finishes that first
		ob.Set, ob.Outcome = true, behavior.Started
		return ob
	}
	// The condition does not hold yet: the next call is due one period after the last one ended, unless that is past the horizon.
	due := last.UpdatedAt.Add(w.Every()).Add(spread(st.ID, cycle+1, w.Every(), st.Jitter))
	// An event about a key of the watch brings the next call forward, but never closer than the gap after the last one: a storm of
	// events is one call per window. An event counts when it came after the last call was made (its Operation was stored), so one that
	// came while the call was under way is not lost; the call may have seen it, and one more call costs little.
	if at, ok := eventAfter(st, w, last.CreatedAt); ok {
		if soonest := last.UpdatedAt.Add(w.WakeGap()); at.Before(soonest) {
			at = soonest
		}
		if at.Before(due) {
			due = at
		}
	}
	if due.After(horizon) {
		due = horizon
	}
	switch {
	case !st.Now.Before(horizon):
		ob.Set, ob.Outcome, ob.End = true, behavior.Failed, watchExpired
	case !st.Now.Before(due):
		ob.Cycle = cycle + 1
	default:
		ob.Set, ob.Outcome, ob.Waiting, ob.Due = true, behavior.Started, true, due
	}
	return ob
}

// firstResult is the result of the first reading of a watch that succeeded and was believed: what the operator "changed" compares
// with. A reading that failed a plausible condition is no baseline. Nil when there is none yet.
func firstResult(ops map[string]op, base string, w *taskplannerWatch) json.RawMessage {
	if o, ok := baseline(ops, base, w); ok {
		return o.Result
	}
	return nil
}

// baseline is the first reading of the watch that succeeded and was believed, and whether there is one. It looks at the cycles that are in
// the ledger, in order: compaction (compact.go) removes old cycles but never this one.
func baseline(ops map[string]op, base string, w *taskplannerWatch) (op, bool) {
	var best op
	bestCycle := 0
	for k, o := range ops {
		if baseKey(k) != base || k == base || o.State != steps.StateSucceeded || !w.Believed(o.Result) {
			continue
		}
		n, _ := strconv.Atoi(k[strings.LastIndexByte(k, '#')+1:])
		if bestCycle == 0 || n < bestCycle {
			best, bestCycle = o, n
		}
	}
	return best, bestCycle > 0
}

// confirmed says that the condition held in the last w.Confirm readings, one after the other with none missing or unreadable.
func confirmed(ops map[string]op, base string, last int, w *taskplannerWatch) bool {
	for c := last; c > last-w.Confirm && c >= 1; c-- {
		o, ok := ops[cycleKey(base, c)]
		if !ok || o.State != steps.StateSucceeded {
			return false
		}
		if holds, err := w.Holds(o.Result, firstResult(ops, base, w)); err != nil || !holds {
			return false
		}
	}
	return last >= w.Confirm
}

// frozen says that the value at the field of the watch was the same in the last w.FrozenAfter readings in a row, each of which was read.
func frozen(ops map[string]op, base string, last int, w *taskplannerWatch) bool {
	if w.FrozenAfter < 2 || last < w.FrozenAfter {
		return false
	}
	var ref json.RawMessage
	for c := last; c > last-w.FrozenAfter; c-- {
		o, ok := ops[cycleKey(base, c)]
		if !ok || o.State != steps.StateSucceeded || !w.Believed(o.Result) { // a reading that was not believed is no still life
			return false
		}
		v, found, err := w.Reading(o.Result)
		if err != nil {
			return false
		}
		if !found { // a value that is not there is a value: a source that never has it is as still as one that always has the same
			v = json.RawMessage(`null`)
		}
		if ref == nil {
			ref = v
		} else if !w.SameReading(ref, v) {
			return false
		}
	}
	return true
}

// maxReadAttempts is how often one read of a watch is tried when its answer is lost.
const maxReadAttempts = 3

// isWatchCycle says that the Operation is one read of a watch: only a watch numbers its Operations with a cycle (cycleKey).
func isWatchCycle(o op) bool { return o.Kind == "capability" && baseKey(o.Key) != o.Key }

// failuresInARow counts the latest cycles that failed or returned a result that cannot be read.
func failuresInARow(ops map[string]op, base string, last int, w *taskplannerWatch) int {
	n := 0
	for c := last; c >= 1; c-- {
		o, ok := ops[cycleKey(base, c)]
		if !ok {
			break
		}
		bad := o.State == steps.StateFailed
		if o.State == steps.StateSucceeded {
			_, err := w.Holds(o.Result, firstResult(ops, base, w))
			bad = err != nil
		}
		if !bad {
			break
		}
		n++
	}
	return n
}

// watchEnd is the reason of the first watch that ended without its condition.
func watchEnd(st *runState) string {
	for _, k := range sortedKeys(observations(st)) {
		if ob := observations(st)[k]; ob.End != "" {
			return ob.End
		}
	}
	return ""
}

func sortedKeys(m map[string]observation) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

// timerWaitID names the wait of one cycle of one leaf: the same on every evaluation, so a restart finds the row it wrote.
func timerWaitID(runID, node string, cycle int) string {
	return runID + "/timer/" + node + "#" + strconv.Itoa(cycle)
}

// parkObservations makes sure that the run is woken when the next call of each waiting watch is due.
func (e *Engine) parkObservations(ctx context.Context, st *runState) error {
	for _, k := range sortedKeys(observations(st)) {
		ob := observations(st)[k]
		if !ob.Waiting {
			continue
		}
		_, cycle, _ := lastCycleOp(st.Ops, ob.Base)
		id := timerWaitID(st.ID, ob.Node, cycle)
		err := e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
			if err := compactWatch(ctx, tx, st, ob.Node, cycle); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `SELECT robotelos_compact_timers($1)`, st.ID); err != nil { // M8: resolved timers are read by nothing
				return fmt.Errorf("engine: compact the timers of %s: %w", st.ID, err)
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at)
				VALUES ($1, $2, $3, $4, 'TIMER', 'OPEN', '', '{}', 1, $5)
				ON CONFLICT (wait_id) DO UPDATE SET expires_at = LEAST(robotelos_engine_waits.expires_at, EXCLUDED.expires_at), updated_at = now()
				 WHERE robotelos_engine_waits.status = 'OPEN' AND robotelos_engine_waits.expires_at > EXCLUDED.expires_at`, id, st.Account, st.Conversation, st.ID, ob.Due)
			if err != nil {
				return fmt.Errorf("engine: write the timer %s: %w", id, err)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("engine: park %s of %s: %w", ob.Node, st.ID, err)
		}
	}
	return nil
}

// resolveDueTimers closes the TIMER waits that the run no longer waits on: those whose time has come, and those of a cycle that an event
// brought forward or that the watch has outlived. What stays open is exactly the wait of each watch that is waiting now.
func (e *Engine) resolveDueTimers(ctx context.Context, st *runState) error {
	keep := []string{}
	for _, k := range sortedKeys(observations(st)) {
		if ob := observations(st)[k]; ob.Waiting {
			_, cycle, _ := lastCycleOp(st.Ops, ob.Base)
			keep = append(keep, timerWaitID(st.ID, ob.Node, cycle))
		}
	}
	kj, _ := json.Marshal(keep)
	return e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'RESOLVED', resolution = 'due', updated_at = now()
			 WHERE run_id = $1 AND kind = 'TIMER' AND status = 'OPEN'
			   AND (expires_at <= now() OR wait_id NOT IN (SELECT jsonb_array_elements_text($2::jsonb)))`, st.ID, string(kj))
		if err != nil {
			return fmt.Errorf("engine: resolve the timers of %s: %w", st.ID, err)
		}
		return nil
	})
}

// hasWatch says whether the plan has a step that observes.
func hasWatch(st *runState) bool {
	if st.Plan == nil {
		return false
	}
	for _, s := range st.Plan.Steps {
		if s.Watch != nil {
			return true
		}
	}
	return false
}
