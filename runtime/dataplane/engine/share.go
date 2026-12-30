// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// Shared readings (epic #592, M7, R2). A thousand people who watch the price of one product would read the shop a thousand times a
// period. When the capability says that its answer depends on the input alone (CapabilityDef.SharedAnswer), a reading of a watch is
// served from a reading of the same capability and the same input (requested_digest) that is younger than the watch's period and
// younger than the watch's own last reading, whoever made it: the source is read once per window, not once per watch. The window is on
// the database clock.
//
// Every run is still authorised for itself: the fire gate and the DISPATCHING mark run as for any reading, and only the call of the
// provider is replaced. The copy is an Operation of the run like any other, SUCCEEDED with the result of the reading it copied, and names
// that reading in shared_from. A copy is never copied, so no reading is older than one window.
//
// Single flight: the decision is made under a transaction advisory lock on the capability and the input. With no reading to copy, a
// reading that another watch is making now (share_lead, DISPATCHING, marked within the window) is waited for; with none, this reading is
// the lead and calls the provider. A lead that fails, or whose engine dies, leaves nothing to copy, and the next watch leads. A follower
// waits at most one period (and at most maxShareWait and a quarter of the lease), then reads for itself and leads. Only a lead whose
// engine still holds its run is waited for. A row that a crash left as a lead or a copy is marked anew on its next attempt. An error of
// the sharing itself falls back to reading the source.
//
// The declaration is the owner's promise that the provider's answer ignores the account and the principal of the call (Call.AccountID,
// Call.Principal): a reading of one account serves another. A provider that answers with per-account credentials must not declare it.

// maxShareWait bounds how long a reading waits for the lead of its window.
const maxShareWait = 30 * time.Second

// sharePoll is how often a follower looks whether the lead has finished.
const sharePoll = 50 * time.Millisecond

// shareable says whether the Operation is a reading of a watch whose capability has a shared answer, and the period of the watch.
func (e *Engine) shareable(st *runState, o op) (time.Duration, bool) {
	if st.Plan == nil || !isWatchCycle(o) || e.toolCarried(o.Capability) {
		// A capability a tool carries out never uses a shared answer: one account's reading must not serve another (ADR 0058 decision 7).
		return 0, false
	}
	def, ok := e.cfg.Catalog.Lookup(o.Capability)
	if !ok || !def.SharedAnswer || def.Kind != taskplanner.KindQuery {
		return 0, false
	}
	for _, s := range st.Plan.Steps {
		if s.Watch != nil && !s.Watch.PureWait() && opKeyFor(st.Plan, "cap:"+s.Key) == baseKey(o.Key) {
			return s.Watch.Every(), true
		}
	}
	return 0, false
}

// sharedReading serves the reading o from a reading of the same input in its window, waiting for one under way. ok is false when this
// reading must call the provider (it is the lead, or it waited long enough).
func (e *Engine) sharedReading(ctx context.Context, st *runState, o op, attempt int, every time.Duration) (json.RawMessage, bool, error) {
	since := time.Time{} // the watch's own last reading: a copy must be younger than what the watch already knows
	if prev, _, ok := lastCycleOpBefore(st.Ops, baseKey(o.Key), o.Key); ok && prev.State == steps.StateSucceeded {
		since = prev.UpdatedAt
	}
	// The wait stays well inside the lease: the run's lease is not renewed while a step runs.
	deadline := time.Now().Add(min(every, maxShareWait, e.cfg.Lease/4))
	for {
		result, decided, lead, err := e.shareDecision(ctx, st, o, attempt, every, since)
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, &notSent{err: ctx.Err()}
			}
			// Sharing is a saving, not a condition of the reading: the source is read as if nothing were shared.
			e.log.Warn("engine: shared reading failed; reading the source", "run", st.ID, "op", o.Key, "error", err)
			return nil, false, nil
		}
		if decided {
			return result, true, nil
		}
		if lead {
			return nil, false, nil
		}
		if time.Now().After(deadline) {
			// The lead is slow: this reading reads for itself and leads, so the watches after it can copy it.
			if err := markLead(ctx, e.cfg.DB, st, o, attempt); err != nil {
				e.log.Warn("engine: shared reading could not lead", "run", st.ID, "op", o.Key, "error", err)
			}
			return nil, false, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, &notSent{err: ctx.Err()}
		case <-time.After(sharePoll):
		}
	}
}

// shareDecision is one look, in one transaction under the lock of the capability and the input: a reading to copy (decided), or a lead
// under way (wait), or none, and this reading becomes the lead.
func (e *Engine) shareDecision(ctx context.Context, st *runState, o op, attempt int, every time.Duration, since time.Time) (result json.RawMessage, decided, lead bool, err error) {
	tx, err := e.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, false, fmt.Errorf("engine: begin shared reading: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ' ' || $2, 592))`, o.Capability, o.Digest); err != nil {
		return nil, false, false, fmt.Errorf("engine: lock shared reading: %w", err)
	}
	var fromRun, fromKey string
	var copied []byte
	err = tx.QueryRowContext(ctx, `
		SELECT run_id, op_key, result FROM robotelos_engine_operations
		 WHERE capability = $1 AND requested_digest = $2 AND kind = 'capability' AND state = 'SUCCEEDED' AND shared_from IS NULL
		   AND share_lead AND updated_at > now() - make_interval(secs => $3) AND updated_at > $4
		   AND NOT (run_id = $5 AND op_key = $6)
		 ORDER BY updated_at DESC LIMIT 1`, o.Capability, o.Digest, every.Seconds(), since, st.ID, o.Key).Scan(&fromRun, &fromKey, &copied)
	switch {
	case err == nil:
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_operations SET shared_from = $3, share_lead = false
			 WHERE run_id = $1 AND op_key = $2 AND state = 'DISPATCHING' AND attempt = $4`, st.ID, o.Key, fromRun+"/"+fromKey, attempt)
		if err != nil {
			return nil, false, false, fmt.Errorf("engine: mark shared reading: %w", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, false, false, fmt.Errorf("engine: shared reading %s of %s: %w", o.Key, st.ID, errStale)
		}
		if err := tx.Commit(); err != nil {
			return nil, false, false, fmt.Errorf("engine: commit shared reading: %w", err)
		}
		return copied, true, false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return nil, false, false, fmt.Errorf("engine: find shared reading: %w", err)
	}
	var waiting bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM robotelos_engine_operations
		 WHERE capability = $1 AND requested_digest = $2 AND kind = 'capability' AND state = 'DISPATCHING' AND share_lead
		   AND updated_at > now() - make_interval(secs => $3) AND NOT (run_id = $4 AND op_key = $5)
		   -- only a lead whose engine still holds its run: the reading of an engine that died is never waited for
		   AND EXISTS (SELECT 1 FROM robotelos_engine_runs r WHERE r.run_id = robotelos_engine_operations.run_id
		                AND r.epoch = robotelos_engine_operations.dispatch_epoch AND r.lease_until > now()))`,
		o.Capability, o.Digest, every.Seconds(), st.ID, o.Key).Scan(&waiting); err != nil {
		return nil, false, false, fmt.Errorf("engine: find a reading under way: %w", err)
	}
	if waiting {
		return nil, false, false, nil
	}
	if err := markLead(ctx, tx, st, o, attempt); err != nil {
		return nil, false, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, false, fmt.Errorf("engine: commit lead: %w", err)
	}
	return nil, false, true, nil
}

// markLead makes the reading a lead that others may copy once it succeeded. A row that a crash left as a copy becomes a lead again.
func markLead(ctx context.Context, tx execer, st *runState, o op, attempt int) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_operations SET share_lead = true, shared_from = NULL
		 WHERE run_id = $1 AND op_key = $2 AND state = 'DISPATCHING' AND attempt = $3`, st.ID, o.Key, attempt); err != nil {
		return fmt.Errorf("engine: lead shared reading: %w", err)
	}
	return nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// lastCycleOpBefore is the latest cycle of the step before the cycle key.
func lastCycleOpBefore(ops map[string]op, base, key string) (op, int, bool) {
	rest := map[string]op{}
	for k, o := range ops {
		if k != key {
			rest[k] = o
		}
	}
	return lastCycleOp(rest, base)
}
