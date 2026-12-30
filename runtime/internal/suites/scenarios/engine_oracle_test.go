//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The engine's invariants (ADR 0002), checked from its tables. A fault test calls
// checkEngine at its end, and watchEngine for its whole length, so every new scenario
// is checked against the same rules without writing them again. This is the engine's
// counterpart of faulttest.CheckJournal; see docs/architecture/fault-injection-strategy.md.
//
// Two kinds of rule. A snapshot rule says what must be true of the rows now
// (engineViolations). A history rule says what must never change once it has been seen
// (the watcher): a finished Operation, a completed run, a counter that went back.

// settledUnsent is true of a ReAct tool call o that was settled without being sent: FAILED with its refusal
// stored, for a reason that its attempt allows. At attempt 0 it was settled at intent or before the mark; at
// attempt 1 after the mark, before tools/call, which only not_sent is (#470). coalesce keeps a NULL error a violation.
const settledUnsent = `o.capability = 'mcp' AND o.state = 'FAILED' AND o.result IS NOT NULL
	AND ((o.attempt = 0 AND coalesce(o.error, '') IN ('not_linked', 'not_allowed', 'invalid_arguments', 'no_tools_in_final_step',
		'no_revision', 'needs_approval', 'user_token', 'release_inactive', 'release_check_unavailable', 'not_sent'))
	  OR (o.attempt = 1 AND coalesce(o.error, '') = 'not_sent'))`

// engineViolations returns every snapshot invariant that does not hold, one line each.
func engineViolations(ctx context.Context, db *sql.DB) ([]string, error) {
	// Each rule is a query that returns one description per offending row.
	rules := []struct{ what, query string }{
		// ADR 0065: every piece of work records its owner, the principal, agent and environment of the request that asked for it.
		{"a run's owner is not the principal, agent and environment of its request", `
			SELECT run_id FROM robotelos_engine_runs
			WHERE (COALESCE(request->'origin'->>'Subject', '') <> '' AND COALESCE(request->>'agent_id', '') <> '') IS DISTINCT FROM (owner_principal IS NOT NULL)
			   OR (owner_principal IS NOT NULL AND (owner_principal <> request->'origin'->>'Subject' OR owner_agent <> request->>'agent_id'
			       OR owner_environment IS DISTINCT FROM COALESCE(request->>'environment', '')))`},
		// One installation serves one environment: work the engine makes from a person's work (an offer to cancel, a follow-up, a round)
		// carries the environment of the run it comes from, or the person would not find it.
		{"one owner's runs name more than one environment", `
			SELECT account_id || '/' || owner_agent || '/' || owner_principal FROM robotelos_engine_runs WHERE owner_principal IS NOT NULL
			GROUP BY account_id, owner_agent, owner_principal HAVING count(DISTINCT COALESCE(owner_environment, '')) > 1`},
		{"a goal's owner is not the owner of the run that made it", `
			SELECT g.goal_id FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id AND r.run_id = 'run_' || substr(g.goal_id, 6)
			WHERE (g.owner_environment, g.owner_agent, g.owner_principal) IS DISTINCT FROM (r.owner_environment, r.owner_agent, r.owner_principal)`},
		{"a standing goal's owner is not the principal, agent and environment of its request", `
			SELECT standing_id FROM robotelos_standing_goals
			WHERE (COALESCE(request->'origin'->>'Subject', '') <> '' AND agent_id <> '') IS DISTINCT FROM (owner_principal IS NOT NULL)
			   OR (owner_principal IS NOT NULL AND (owner_principal <> request->'origin'->>'Subject' OR owner_agent <> agent_id
			       OR owner_environment IS DISTINCT FROM COALESCE(request->>'environment', '')))`},
		{"a standing goal has another owner than the run that set it up", `
			SELECT s.standing_id FROM robotelos_standing_goals s JOIN robotelos_engine_runs r
			  ON s.standing_id = 'std_' || substr(encode(sha256(convert_to('standing/' || r.run_id, 'UTF8')), 'hex'), 1, 24)
			WHERE (s.owner_environment, s.owner_agent, s.owner_principal) IS DISTINCT FROM (r.owner_environment, r.owner_agent, r.owner_principal)`},
		{"a round of a standing goal has another owner than its standing goal", `
			SELECT s.standing_id || '/' || sl.slot FROM robotelos_standing_slots sl JOIN robotelos_standing_goals s USING (standing_id)
			JOIN robotelos_engine_runs r ON r.run_id = sl.run_id
			WHERE (r.owner_environment, r.owner_agent, r.owner_principal) IS DISTINCT FROM (s.owner_environment, s.owner_agent, s.owner_principal)`},
		{"a paused run has no reason", `
			SELECT run_id FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason = ''`},
		{"a completed run still has a wake-up (something changed it after it finished)", `
			SELECT run_id FROM robotelos_engine_runs WHERE status = 'COMPLETED' AND wake_at IS NOT NULL`},
		{"a completed run has an Operation that did not succeed", `
			SELECT r.run_id || '/' || o.op_key || ' is ' || o.state
			FROM robotelos_engine_runs r JOIN robotelos_engine_operations o USING (run_id)
			WHERE r.status = 'COMPLETED' AND o.state <> 'SUCCEEDED' AND o.op_key NOT LIKE 'p/%'
			  -- except a report that asked and gave up: its question was told with a later turn and answered (design-lost-question.md, L1b),
			  -- so no question of the run is still marked untold
			  AND NOT (o.state = 'FAILED' AND o.op_key LIKE 'r/ask/%' AND o.capability = 'conversation.post' AND NOT EXISTS (
			    SELECT 1 FROM robotelos_engine_waits w WHERE w.run_id = o.run_id AND w.untold_since IS NOT NULL))
			  -- except the question what a step is for: when it fails, the step goes on without a relation (refer.go)
			  AND NOT (o.state = 'FAILED' AND o.op_key LIKE 'refer/%' AND o.kind = 'model')
			  -- except a read of a watch that failed and was tolerated: a later cycle of the same step succeeded (observe.go)
			  AND NOT (o.state = 'FAILED' AND o.op_key ~ '#[0-9]+$' AND EXISTS (
			    SELECT 1 FROM robotelos_engine_operations s WHERE s.run_id = o.run_id AND s.state = 'SUCCEEDED'
			      AND regexp_replace(s.op_key, '#[0-9]+$', '') = regexp_replace(o.op_key, '#[0-9]+$', '')
			      AND substring(s.op_key from '#([0-9]+)$')::int > substring(o.op_key from '#([0-9]+)$')::int))
			  -- except a ReAct tool call that was settled without being sent, with its refusal stored (settledUnsent)
			  AND NOT (` + settledUnsent + ` AND o.result_digest IS NOT NULL)
			  -- except a never-sent Operation that a replan cancelled when it pinned the capability anew: the same step
			  -- (c/<8 hex>/<step>, the step from character 12) succeeded under another name
			  AND NOT (o.state = 'CANCELLED' AND o.attempt = 0 AND EXISTS (
			    SELECT 1 FROM robotelos_engine_operations s
			    WHERE s.run_id = o.run_id AND s.state = 'SUCCEEDED' AND o.op_key LIKE 'c/%' AND s.op_key LIKE 'c/%'
			      AND s.op_key <> o.op_key AND substr(s.op_key, 12) = substr(o.op_key, 12)))
			  -- except a reminder of a question that was answered before the reminder was sent (staleReminder)
			  AND NOT (o.state = 'CANCELLED' AND o.op_key LIKE 'r/ask/remind/%' AND EXISTS (
			    SELECT 1 FROM robotelos_engine_waits w WHERE w.run_id = o.run_id AND w.wait_id = split_part(o.op_key, '/', 4) AND w.status = 'RESOLVED'))
			  -- except a step refused with evidence that nothing was done (NOT_APPLIED), which a later revision of the plan took out
			  -- (robotelos/robotelos#293: a run that stopped revisable and was taken up by a change). The refusal is history of the replaced
			  -- plan, kept in the ledger, and nothing was done; a refusal without evidence, or a step the current plan still has, still breaks
			  -- the rule
			  AND NOT (o.state = 'FAILED' AND o.outcome_code = 'NOT_APPLIED' AND r.plan_revision > 1 AND o.op_key LIKE 'c/%' AND NOT EXISTS (
			    SELECT 1 FROM jsonb_array_elements(r.plan::jsonb -> 'steps') st WHERE substr(o.op_key, 12) = st ->> 'key'))
			  -- except a cancel refused because the booking was not processed yet, which was sent again and succeeded (ADR 0061)
			  AND NOT (o.state = 'FAILED' AND o.outcome_code = 'NOT_APPLIED' AND EXISTS (
			    SELECT 1 FROM robotelos_engine_operations s
			    WHERE s.run_id = o.run_id AND s.op_key = o.op_key || '~again' AND s.state = 'SUCCEEDED'))
			  -- except a branch that was refused while another branch of its set succeeded
			  AND NOT (o.state = 'FAILED' AND EXISTS (
			    SELECT 1 FROM jsonb_array_elements(r.plan::jsonb -> 'alternatives') a,
			         jsonb_array_elements_text(a -> 'branches') mine, jsonb_array_elements_text(a -> 'branches') other,
			         robotelos_engine_operations s
			    WHERE right(o.op_key, length(mine) + 1) = '/' || mine AND other <> mine
			      AND s.run_id = o.run_id AND right(s.op_key, length(other) + 1) = '/' || other AND s.state = 'SUCCEEDED'))`},
		{"a completed run's goal is not ACHIEVED", `
			SELECT r.run_id || ' goal ' || g.goal_id || ' is ' || g.status
			FROM robotelos_engine_runs r JOIN robotelos_goals g ON g.goal_id = r.goal_id
			WHERE r.status = 'COMPLETED' AND g.status <> 'ACHIEVED'`},
		{"a run has a goal without a plan, or a plan without a goal", `
			SELECT run_id FROM robotelos_engine_runs WHERE (goal_id IS NULL) <> (plan IS NULL)`},
		{"a run has an owner without a lease, or a lease without an owner", `
			SELECT run_id FROM robotelos_engine_runs WHERE (owner = '') <> (lease_until IS NULL)`},
		{"the fact sequence is below the number of succeeded Operations (each result is a fact)", `
			SELECT r.run_id || ' fact_seq ' || r.fact_seq || ' < ' || count(*)
			FROM robotelos_engine_runs r JOIN robotelos_engine_operations o USING (run_id)
			WHERE o.state = 'SUCCEEDED' GROUP BY r.run_id, r.fact_seq HAVING r.fact_seq < count(*)`},
		{"an Operation was dispatched by a later epoch than the run's", `
			SELECT o.run_id || '/' || o.op_key || ' epoch ' || o.dispatch_epoch || ' > ' || r.epoch
			FROM robotelos_engine_operations o JOIN robotelos_engine_runs r USING (run_id) WHERE o.dispatch_epoch > r.epoch`},
		{"a succeeded Operation has no result or no result digest", `
			SELECT run_id || '/' || op_key FROM robotelos_engine_operations
			WHERE state = 'SUCCEEDED' AND (result IS NULL OR result_digest IS NULL)`},
		{"an Operation that did not succeed has a result digest", `
			SELECT o.run_id || '/' || o.op_key || ' is ' || o.state FROM robotelos_engine_operations o
			WHERE o.state <> 'SUCCEEDED' AND o.result_digest IS NOT NULL
			  -- except a ReAct tool call that was settled without being sent
			  AND NOT (` + settledUnsent + `)`},
		{"a succeeded Operation was never dispatched (attempt 0)", `
			SELECT run_id || '/' || op_key FROM robotelos_engine_operations WHERE state = 'SUCCEEDED' AND attempt < 1`},
		{"an Operation is DISPATCHING but records no dispatching epoch", `
			SELECT run_id || '/' || op_key FROM robotelos_engine_operations WHERE state = 'DISPATCHING' AND dispatch_epoch < 1`},
		{"an Operation's idempotency key is not run id / operation key (a capability step: conversation id / operation key / input digest, and /n with n a positive number without a leading zero when a superseding step released it, and /undone-m when the world undid m effects of it, and at the end the id of the run's own approved question that said that it was done before)", `
			SELECT o.run_id || '/' || o.op_key FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
			CROSS JOIN LATERAL (SELECT r.conversation_id || '/' || o.op_key || '/' || left(substr(o.requested_digest, 8), 12) AS base) b
			CROSS JOIN LATERAL (SELECT COALESCE((SELECT left(o.idempotency_key, -length('/' || w.wait_id)) FROM robotelos_engine_waits w
				WHERE w.run_id = o.run_id AND w.kind = 'APPROVAL' AND w.resolution = 'APPROVED' AND w.payload::jsonb ->> 'done_before' = 'true'
				  AND w.node_key = 'await:' || split_part(o.op_key, '/', 3) AND right(o.idempotency_key, length(w.wait_id) + 1) = '/' || w.wait_id), o.idempotency_key) AS key) k
			WHERE NOT CASE WHEN o.op_key LIKE 'c/%' AND r.conversation_id <> ''
				THEN k.key = b.base
					OR (starts_with(k.key, b.base || '/') AND substr(k.key, length(b.base) + 2) ~ '^([1-9][0-9]*|undone-[1-9][0-9]*|[1-9][0-9]*/undone-[1-9][0-9]*)$')
				ELSE o.idempotency_key = o.run_id || '/' || o.op_key END`},
		{"a fact comes from an Operation that did not succeed (or does not exist)", `
			SELECT f.scope_id || '/' || f.key || ' from ' || f.source FROM robotelos_facts f
			WHERE f.source LIKE 'run_%/%' AND NOT EXISTS (
				SELECT 1 FROM robotelos_engine_operations o WHERE o.run_id || '/' || o.op_key = f.source AND o.state = 'SUCCEEDED')`},
	}
	var out []string
	for _, r := range rules {
		rows, err := db.QueryContext(ctx, r.query)
		if err != nil {
			return nil, fmt.Errorf("engine rule %q: %w", r.what, err)
		}
		for rows.Next() {
			var who string
			if err := rows.Scan(&who); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("engine rule %q: %w", r.what, err)
			}
			out = append(out, r.what+": "+who)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("engine rule %q: %w", r.what, err)
		}
		_ = rows.Close()
	}
	return out, nil
}

// checkEngine fails the test if a snapshot invariant does not hold.
func checkEngine(tb testing.TB, db *sql.DB) {
	tb.Helper()
	v, err := engineViolations(context.Background(), db)
	if err != nil {
		tb.Fatalf("check the engine's invariants: %v", err)
	}
	for _, line := range v {
		tb.Errorf("engine invariant broken: %s", line)
	}
}

// engineWatcher polls the engine's tables and records every history rule that breaks.
type engineWatcher struct {
	db   *sql.DB
	stop chan struct{}
	done chan struct{}

	off        atomic.Bool
	mu         sync.Mutex
	violations []string
	runs       map[string]runSeen
	ops        map[string]opSeen
}

type runSeen struct {
	status                   string
	epoch, progress, factSeq int64
}

type opSeen struct {
	state, digest string
	attempt       int
}

// watchEngine starts the watcher. It stops and checks when the test ends.
func watchEngine(tb testing.TB, db *sql.DB) *engineWatcher {
	tb.Helper()
	w := &engineWatcher{db: db, stop: make(chan struct{}), done: make(chan struct{}), runs: map[string]runSeen{}, ops: map[string]opSeen{}}
	go w.loop()
	tb.Cleanup(func() {
		close(w.stop)
		<-w.done
		if w.off.Load() {
			return
		}
		checkEngine(tb, db)
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, v := range w.violations {
			tb.Errorf("engine history broken: %s", v)
		}
	})
	return w
}

// disable turns the final checks off, for a test that corrupts the rows on purpose.
func (w *engineWatcher) disable() { w.off.Store(true) }

func (w *engineWatcher) loop() {
	defer close(w.done)
	for {
		select {
		case <-w.stop:
			return
		case <-time.After(5 * time.Millisecond):
			w.sample()
		}
	}
}

func (w *engineWatcher) fail(format string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.violations) < 20 {
		w.violations = append(w.violations, fmt.Sprintf(format, args...))
	}
}

func (w *engineWatcher) sample() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rows, err := w.db.QueryContext(ctx, `SELECT run_id, status, epoch, progress_version, fact_seq FROM robotelos_engine_runs`)
	if err != nil {
		return // the database may be going away at the end of the test
	}
	seenRuns := map[string]runSeen{}
	for rows.Next() {
		var id string
		var r runSeen
		if rows.Scan(&id, &r.status, &r.epoch, &r.progress, &r.factSeq) == nil {
			seenRuns[id] = r
		}
	}
	_ = rows.Close()
	orows, err := w.db.QueryContext(ctx, `SELECT run_id || '/' || op_key, state, coalesce(result_digest, ''), attempt FROM robotelos_engine_operations`)
	if err != nil {
		return
	}
	seenOps := map[string]opSeen{}
	for orows.Next() {
		var id string
		var o opSeen
		if orows.Scan(&id, &o.state, &o.digest, &o.attempt) == nil {
			seenOps[id] = o
		}
	}
	_ = orows.Close()

	for id, now := range seenRuns {
		before, ok := w.runs[id]
		if !ok {
			continue
		}
		switch {
		case now.epoch < before.epoch:
			w.fail("run %s: the epoch went back from %d to %d", id, before.epoch, now.epoch)
		case now.progress < before.progress:
			w.fail("run %s: progress_version went back from %d to %d", id, before.progress, now.progress)
		case now.factSeq < before.factSeq:
			w.fail("run %s: fact_seq went back from %d to %d", id, before.factSeq, now.factSeq)
		case before.status == "COMPLETED" && now != before:
			w.fail("run %s: changed after it was completed (%+v -> %+v)", id, before, now)
		}
	}
	for id, now := range seenOps {
		before, ok := w.ops[id]
		if !ok {
			continue
		}
		switch {
		case now.attempt < before.attempt:
			w.fail("operation %s: the attempt went back from %d to %d", id, before.attempt, now.attempt)
		case before.state == "SUCCEEDED" && now != before:
			w.fail("operation %s: changed after it succeeded (%+v -> %+v)", id, before, now)
		}
	}
	w.runs, w.ops = seenRuns, seenOps
}

// ---- the oracle is itself tested: corrupt a finished run and it must say so ---------

func corruptCases() []struct{ name, sql, want string } {
	return []struct{ name, sql, want string }{
		{"a completed run with a wake-up", `UPDATE robotelos_engine_runs SET wake_at = now()`, "still has a wake-up"},
		{"a paused run without a reason", `UPDATE robotelos_engine_runs SET status = 'PAUSED', pause_reason = '', wake_at = NULL`, "paused run has no reason"},
		{"an owner without a lease", `UPDATE robotelos_engine_runs SET owner = 'engine-x', lease_until = NULL`, "owner without a lease"},
		{"a fact sequence below the results", `UPDATE robotelos_engine_runs SET fact_seq = 0`, "fact sequence is below"},
		{"an Operation from a later epoch", `UPDATE robotelos_engine_operations SET dispatch_epoch = 99 WHERE op_key LIKE 'c/%'`, "later epoch"},
		{"a succeeded Operation without a digest", `UPDATE robotelos_engine_operations SET result_digest = NULL WHERE op_key LIKE 'c/%'`, "no result or no result digest"},
		{"a failed Operation in a completed run", `UPDATE robotelos_engine_operations SET state = 'FAILED' WHERE op_key LIKE 'c/%'`, "did not succeed"},
		{"a never-sent cancelled Operation with no replacement", `UPDATE robotelos_engine_operations SET state = 'CANCELLED', attempt = 0, result_digest = NULL
			WHERE (run_id, op_key) = (SELECT run_id, op_key FROM robotelos_engine_operations WHERE op_key LIKE 'c/%' ORDER BY op_key LIMIT 1)`, "did not succeed"},
		{"a succeeded Operation never dispatched", `UPDATE robotelos_engine_operations SET attempt = 0 WHERE op_key LIKE 'c/%'`, "never dispatched"},
		{"a wrong idempotency key", `UPDATE robotelos_engine_operations SET idempotency_key = 'x' WHERE op_key LIKE 'c/%'`, "idempotency key"},
		{"a release number of zero", `UPDATE robotelos_engine_operations SET idempotency_key = idempotency_key || '/0' WHERE op_key LIKE 'c/%'`, "idempotency key"},
		{"a release number with a leading zero", `UPDATE robotelos_engine_operations SET idempotency_key = idempotency_key || '/01' WHERE op_key LIKE 'c/%'`, "idempotency key"},
		{"a release number that is no number", `UPDATE robotelos_engine_operations SET idempotency_key = idempotency_key || '/x' WHERE op_key LIKE 'c/%'`, "idempotency key"},
		{"two release numbers", `UPDATE robotelos_engine_operations SET idempotency_key = idempotency_key || '/1/2' WHERE op_key LIKE 'c/%'`, "idempotency key"},
		{"a goal that is not achieved", `UPDATE robotelos_goals SET status = 'ACTIVE'`, "goal is not ACHIEVED"},
		{"an Operation dispatching without an epoch", `UPDATE robotelos_engine_operations SET state = 'DISPATCHING', dispatch_epoch = 0, result_digest = NULL WHERE op_key LIKE 'c/%'`, "records no dispatching epoch"},
		{"a plan without a goal", `UPDATE robotelos_engine_runs SET plan = NULL`, "without a plan"},
		{"a fact from an Operation that does not exist", `UPDATE robotelos_facts SET source = 'run_x/c/none'`, "fact comes from an Operation"},
	}
}

func TestEngineOracleAcceptsAFinishedRun(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.run(r.engine("engine-1", r.engineDB(), engine.Hooks{}, r.rest))
	r.requireDoneOnce()
	v, err := engineViolations(r.ctx, r.admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 0 {
		t.Fatalf("a normal finished run breaks the invariants: %s", strings.Join(v, "; "))
	}
}

func TestEngineOracleNamesEveryCorruption(t *testing.T) {
	for _, tc := range corruptCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := newFaultRig(t, RestaurantCatalog())
			r.run(r.engine("engine-1", r.engineDB(), engine.Hooks{}, r.rest))
			r.waitStatus("COMPLETED")
			r.stopEngines()     // an engine still running would put the rows right again
			r.watcher.disable() // this test corrupts the rows on purpose
			if _, err := r.admin.ExecContext(r.ctx, tc.sql); err != nil {
				t.Fatalf("%v\n%s", err, tc.sql)
			}
			v, err := engineViolations(r.ctx, r.admin)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(v, "\n"), tc.want) {
				t.Fatalf("after %q the oracle says %q, want a line containing %q", tc.name, v, tc.want)
			}
		})
	}
}

// The key of a step that a superseding step released ends in /n, n a positive number: the oracle accepts that shape and no other.
func TestEngineOracleAcceptsAReleasedKey(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.run(r.engine("engine-1", r.engineDB(), engine.Hooks{}, r.rest))
	r.waitStatus("COMPLETED")
	r.stopEngines()
	r.watcher.disable()
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_operations SET idempotency_key = idempotency_key || '/12' WHERE op_key LIKE 'c/%'`); err != nil {
		t.Fatal(err)
	}
	v, err := engineViolations(r.ctx, r.admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 0 {
		t.Fatalf("a released key /12 is refused: %s", strings.Join(v, "; "))
	}
}
