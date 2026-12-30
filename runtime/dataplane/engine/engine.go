// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// ReportCapability posts a message to the conversation. It is a system capability: a
// plan cannot name it, the engine uses it to tell the user the outcome.
const ReportCapability = "conversation.post"

const maxModelAttempts = 3

// DefaultReleaseTimeout bounds giving a claim back when Config.ReleaseTimeout is zero.
const DefaultReleaseTimeout = 5 * time.Second

// MaxReportAttempts is how often a message of the system (a report, a status line) is tried before it is given up. The last try of a report
// that a goal was reached posts a fixed sentence when no model can write it (goalagent.Reporter), so it fails only when nothing can be posted. A model that cannot write it
// after this many tries will not on the next one; trying for ever kept the model busy and starved every other run.
const MaxReportAttempts = 5

// Engine claims runs and moves them forward.
type Engine struct {
	cfg Config
	log *slog.Logger
	tel *telemetry
	// passes are the passes that are running (workers.go).
	passes passes
	// held are the runs that the workers of this engine are on.
	held held
}

// New returns an Engine. Lease, Poll, ModelTimeout and AbandonPoll default to 75 s, 100 ms,
// DefaultModelTimeout and 500 ms.
func New(cfg Config) (*Engine, error) {
	if cfg.DB == nil || cfg.Model == nil || cfg.Catalog == nil || cfg.Policy == nil || cfg.Owner == "" {
		return nil, errors.New("engine: DB, Owner, Model, Catalog and Policy are required")
	}
	if cfg.Lease <= 0 {
		cfg.Lease = 75 * time.Second
	}
	if cfg.Poll <= 0 {
		cfg.Poll = 100 * time.Millisecond
	}
	if cfg.ModelTimeout <= 0 {
		cfg.ModelTimeout = DefaultModelTimeout
	}
	if cfg.MaxModelCalls <= 0 {
		cfg.MaxModelCalls = DefaultMaxModelCalls
	}
	if cfg.AbandonPoll <= 0 {
		cfg.AbandonPoll = 500 * time.Millisecond
	}
	if cfg.BackgroundWait <= 0 {
		cfg.BackgroundWait = DefaultBackgroundWait
	}
	if cfg.ReleaseTimeout <= 0 {
		cfg.ReleaseTimeout = DefaultReleaseTimeout
	}
	if cfg.AnswerGrace <= 0 {
		cfg.AnswerGrace = DefaultAnswerGrace
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 1
	}
	e := &Engine{cfg: cfg, log: cfg.Logger, tel: newTelemetry(cfg.Telemetry)}
	if err := e.checkSources(); err != nil {
		return nil, err
	}
	return e, nil
}

// RunOnce claims one run that has something to do and processes it. It reports
// whether there was one. A pending command claims its run before wake_at, except while a failed model
// call waits for its retry: then only ABANDON does. A run whose lease was never given back is claimed once the lease ends.
func (e *Engine) RunOnce(ctx context.Context) (bool, error) {
	defer e.passes.begin()() // a pass that failed is a finished pass
	c, err := e.claim(ctx)
	if c == nil {
		return false, err
	}
	return true, e.work(ctx, *c)
}

// claimed is a run that this engine holds the lease of.
type claimed struct {
	runID, conversation, traceparent string
	epoch                            int64
}

// claim takes the next run that has something to do; nil when there is none.
func (e *Engine) claim(ctx context.Context) (*claimed, error) {
	var c claimed
	err := e.cfg.DB.QueryRowContext(ctx, `
		UPDATE robotelos_engine_runs
		SET epoch = epoch + 1, owner = $1, lease_until = now() + make_interval(secs => $2), updated_at = now(),
		    -- A lease that is still set was not given back: the engine that held it died while it worked on the run (R3, quarantine.go).
		    crash_streak = CASE WHEN lease_until IS NOT NULL THEN crash_streak + 1 ELSE crash_streak END
		WHERE run_id = (
			SELECT r.run_id FROM robotelos_engine_runs r
			-- Only these can be claimed: a run that is going, and a paused one with a command that is not decided on yet. Both come from an
			-- index that holds nothing else, so runs that ended cost nothing, however many there are (robotelos/robotelos#1057). The conditions
			-- below decide as if this one were not there.
			WHERE r.run_id = ANY (ARRAY(SELECT g.run_id FROM robotelos_engine_runs g WHERE g.status = 'RUNNING'
			                            UNION SELECT p.run_id FROM robotelos_engine_commands p WHERE p.status = 'PENDING'))
			  AND ((r.status = 'RUNNING'
			  -- A lease that was not given back is work that an engine died in, failed to release, or outlived (a pass longer than the
			  -- lease counts as a death, quarantine.go): it is taken up as soon as the lease ends, even when the run was woken by a command
			  -- (a yes, an answer) and its wake time is still the end of the wait the command answered.
			  AND (r.lease_until IS NOT NULL
			       OR (r.wake_at IS NOT NULL AND r.wake_at <= now())
			       OR EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.status = 'PENDING'
			                   AND (c.kind NOT IN ('REPLAN', 'FACT_CHANGED')
			                        OR NOT EXISTS (SELECT 1 FROM robotelos_goals g WHERE g.goal_id = r.goal_id AND g.status = 'SUSPENDED'))
			                   AND (c.kind = 'ABANDON' OR r.wake_at IS NULL OR r.wake_at <= now()
			                        OR NOT EXISTS (SELECT 1 FROM robotelos_engine_operations o
			                                        WHERE o.run_id = r.run_id AND o.kind = 'model' AND o.state = 'UNKNOWN')))))
			       -- A paused run is claimed only to apply a stop the person asked for, never one that was applied before, and not before
			       -- the pause after a failed try (release).
			       OR (r.status = 'PAUSED' AND (r.wake_at IS NULL OR r.wake_at <= now())
			           AND EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind = 'ABANDON' AND c.status = 'PENDING')
			           AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind = 'ABANDON' AND c.status = 'APPLIED'))
			       -- or, when it stopped revisable, to take up a change of its plan (robotelos/robotelos#293); the same condition as step.
			       OR (r.status = 'PAUSED' AND r.revisable AND (r.wake_at IS NULL OR r.wake_at <= now())
			           AND EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind IN ('REPLAN', 'FACT_CHANGED') AND c.status = 'PENDING')))
			  AND (r.lease_until IS NULL OR r.lease_until < now())
			  -- A plan with a step this engine does not implement is left to an engine that does: an engine that ignored the step would
			  -- do the rest of the plan and could achieve a goal, which is final, without what the step waits for.
			  AND ($3 OR r.plan IS NULL OR NOT jsonb_path_exists(r.plan::jsonb, '$.steps[*].watch'))
			  -- So is a plan of a format that this engine does not know (planformat.go).
			  AND (r.plan IS NULL OR COALESCE((r.plan->>'needs')::int, 1) <= $7)
			  -- A run that killed every engine that took it, even while it was being stopped, is parked for an operator (quarantine.go).
			  AND r.crash_streak < $4
			  -- A run that a worker of this engine is on is not taken by another one, also when its pass outlived the lease (workers.go).
			  AND r.run_id <> ALL($6::text[])
			-- A run a person waits for comes first; background work waits behind it, but never longer than the fairness bound
			-- (claimclass.go). Background work is a run a schedule started, or a run whose plan watches a source. A run with a person's
			-- command pending, or woken by a command only (no wake time), keeps its place: a command is a person's.
			ORDER BY ((COALESCE(r.request->>'class', '') = 'background'
			           OR (r.plan IS NOT NULL AND jsonb_path_exists(r.plan::jsonb, '$.steps[*].watch')))
			          AND r.wake_at IS NOT NULL AND r.wake_at > now() - make_interval(secs => $5)
			          AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.status = 'PENDING')),
			         r.wake_at
			LIMIT 1
			FOR UPDATE SKIP LOCKED)
		RETURNING run_id, epoch, conversation_id, traceparent`, e.cfg.Owner, e.cfg.Lease.Seconds(), !e.cfg.Hooks.NoWatch, parkAfter(e.cfg.MaxCrashes),
		e.cfg.BackgroundWait.Seconds(), e.held.list(), e.planFormat()).Scan(&c.runID, &c.epoch, &c.conversation, &c.traceparent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: claim: %w", err)
	}
	e.held.add(c.runID)
	return &c, nil
}

// work processes a claimed run.
func (e *Engine) work(ctx context.Context, c claimed) error {
	defer e.held.remove(c.runID)
	ctx, span := e.tel.startProcess(ctx, c.runID, c.conversation, c.traceparent)
	defer span.End()
	return e.process(ctx, c.runID, c.epoch)
}

// ---- the run ------------------------------------------------------------------

type op struct {
	Key, Kind, Capability string
	Input                 json.RawMessage
	Digest, IdemKey       string
	State                 steps.OpState
	Attempt               int
	DispatchEpoch         int64
	Result                json.RawMessage
	ResultDigest          string // as stored when the result was recorded
	Error                 string
	// OutcomeCode is the evidence of how the Operation ended (issue #46): codeNotApplied,
	// codeResultUnreadable, or empty.
	OutcomeCode string
	// KeySuffix is put at the end of the idempotency key of an Operation that is made now (onceMoreKey). It is not read back.
	KeySuffix string
	// UpdatedAt is when the Operation last changed, by the clock of the database.
	UpdatedAt time.Time
	// CreatedAt is when the Operation was stored, which is before it was sent.
	CreatedAt time.Time
	// Age is how long ago the Operation last changed and SinceMade how long ago it was stored, by the clock of the database when it was read.
	Age, SinceMade time.Duration
}

// The closed set of outcome codes of an Operation (migration 20261210120000).
const (
	// codeNotApplied: the provider said that nothing was done. Only this refusal, and the person's no
	// to an approval, hands a set of alternatives to its next branch.
	codeNotApplied = "NOT_APPLIED"
	// codeResultUnreadable: the provider said that it was done and the result cannot be read. The
	// Operation is UNKNOWN: it is neither looked up nor sent again, and the run stops uncertain.
	codeResultUnreadable = "RESULT_UNREADABLE"
)

type runState struct {
	ID, Account, Conversation string
	// Now is the time of the database, read with the run when its plan has a watch or a handoff: no decision about time uses the clock of the process.
	Now                      time.Time
	Request                  Request
	GoalID                   string
	CreatedAt                time.Time
	Plan                     *taskplanner.Plan
	Status                   RunStatus
	Epoch, Progress, FactSeq int64
	Ops                      map[string]op
	// CrashStreak counts the claims in a row whose engine died before it gave the run back (quarantine.go).
	CrashStreak int
	// Jitter is Config.WatchJitter, for observe, which is a pure function of the state (spread.go).
	Jitter time.Duration
	// Lineage is the lineage root of the conversation, as stored on the run (COALESCE(lineage_root, conversation_id)): the supersede
	// ledger, the key of a capability step and the supersede lock are scoped by it (design-cancel-with-approval.md 3.6).
	Lineage string
	// Abandon is the person's command to stop the run, while the engine is not finished with it.
	Abandon *abandonCmd
	// Approvals are the approvals the run asked for, by the node of the tree that waits for them,
	// and ApprovalCmds the person's yes or no that the engine has not decided on yet.
	Approvals    map[string]approvalRow
	ApprovalCmds []approvalCmd
	// Replan is the person's wish to change the plan, while the engine is not finished with it, and
	// PlanRevision the revision of the plan the run follows (the first is 1).
	Replan       *replanCmd
	PlanRevision int
	// Observed is when an event last came for each key that a watch of the plan names (observation.go).
	Observed map[string]time.Time
	// Revisable is the mark of a PAUSED run that stopped for a business reason (revisableStop): a change of the person takes it up again.
	Revisable bool
	// OpenInputs are the steps of the plan that wait for the person's input: a step with an open obligation is not sent.
	OpenInputs map[string]bool
	// InputWait and InputUntold are, for each of those steps, the wait of its question and whether that question could not be told.
	InputWait   map[string]string
	InputUntold map[string]bool
	// Suspended says that the goal waits because the person said so.
	Suspended bool
	// InputUntil is when each of those questions lapses, and LapsedInputs how many have: a step whose question lapsed is never sent.
	InputUntil   map[string]time.Time
	LapsedInputs int
	// AnswerCmds are the person's answers to those obligations that the engine has not decided on yet.
	AnswerCmds []answerCmd
	// PauseCmds are the person's wishes to wait or to go on that the engine has not decided on yet.
	PauseCmds []pauseCmd
	// ChangeCmds are the person's changes of values that the engine has not decided on yet.
	ChangeCmds []changeCmd
	// Unanswered are the Operations whose provider took the request and has not answered it (later.go): their steps are not done.
	Unanswered map[string]*pending
	// Early are the cancels refused while their booking was only requested, by Operation key (again.go).
	Early map[string]*early
	// Affected is what rests on the thing whose undoing the run follows, until the person was told something (affected.go).
	Affected *affected
}

func (e *Engine) load(ctx context.Context, runID string) (runState, error) {
	st := runState{ID: runID, Ops: map[string]op{}, Jitter: e.cfg.WatchJitter}
	var request []byte
	var goal sql.NullString
	var plan []byte
	var ownerEnv string
	err := e.cfg.DB.QueryRowContext(ctx, `
		SELECT account_id, conversation_id, COALESCE(lineage_root, conversation_id), request, goal_id, plan, status, epoch, progress_version, fact_seq, created_at, plan_revision, revisable, crash_streak,
		       COALESCE(owner_environment, '')
		FROM robotelos_engine_runs WHERE run_id = $1`, runID).
		Scan(&st.Account, &st.Conversation, &st.Lineage, &request, &goal, &plan, &st.Status, &st.Epoch, &st.Progress, &st.FactSeq, &st.CreatedAt, &st.PlanRevision, &st.Revisable, &st.CrashStreak,
			&ownerEnv)
	if err != nil {
		return st, fmt.Errorf("engine: load run %s: %w", runID, err)
	}
	if err := json.Unmarshal(request, &st.Request); err != nil {
		return st, fmt.Errorf("engine: decode request of %s: %w", runID, err)
	}
	if st.Request.Environment == "" {
		// A run asked before requests carried the environment: the one its owner was given (FillOwners), so that the work it
		// makes (a goal, a standing goal, a follow-up) has the same owner.
		st.Request.Environment = ownerEnv
	}
	st.GoalID = goal.String
	if len(plan) > 0 {
		var p taskplanner.Plan
		if err := json.Unmarshal(plan, &p); err != nil {
			return st, fmt.Errorf("%w of %s: %w", errPlanUnreadable, runID, err)
		}
		if p.Needs > e.planFormat() {
			return st, fmt.Errorf("%w of %s: format %d", errPlanFormat, runID, p.Needs)
		}
		if err := p.Verify(); err != nil {
			return st, fmt.Errorf("%w of %s: %w", errPlanUnreadable, runID, err)
		}
		st.Plan = &p
	}
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT op_key, kind, capability, input, requested_digest, idempotency_key, state, attempt, dispatch_epoch, result, result_digest, error, coalesce(outcome_code, ''), updated_at, created_at,
		       extract(epoch FROM now() - updated_at)::float8, extract(epoch FROM now() - created_at)::float8
		FROM robotelos_engine_operations WHERE run_id = $1`, runID)
	if err != nil {
		return st, fmt.Errorf("engine: load operations of %s: %w", runID, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var o op
		var input, result []byte
		var resultDigest sql.NullString
		var age, made float64
		if err := rows.Scan(&o.Key, &o.Kind, &o.Capability, &input, &o.Digest, &o.IdemKey, &o.State, &o.Attempt, &o.DispatchEpoch, &result, &resultDigest, &o.Error, &o.OutcomeCode, &o.UpdatedAt, &o.CreatedAt, &age, &made); err != nil {
			return st, fmt.Errorf("engine: scan operation: %w", err)
		}
		o.Input, o.Result, o.ResultDigest = input, result, resultDigest.String
		o.Age, o.SinceMade = time.Duration(age*float64(time.Second)), time.Duration(made*float64(time.Second))
		st.Ops[o.Key] = o
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	e.markUnanswered(&st)
	if err := e.markCancelled(ctx, &st); err != nil {
		return st, err
	}
	if err := e.markEarly(ctx, &st); err != nil {
		return st, err
	}
	if st.Abandon, err = e.loadAbandon(ctx, runID); err != nil {
		return st, err
	}
	if hasTimer(&st) {
		if err := e.cfg.DB.QueryRowContext(ctx, `SELECT now()`).Scan(&st.Now); err != nil {
			return st, fmt.Errorf("engine: read the time of %s: %w", runID, err)
		}
	}
	if hasWatch(&st) {
		if err := e.loadObserved(ctx, &st); err != nil {
			return st, err
		}
	}
	// Everything below is read for the goal path only: step takes a ReAct run to its strategy before it looks at any of it.
	if st.Request.Strategy == steps.StrategyReact {
		return st, nil
	}
	if err := e.loadApprovals(ctx, &st); err != nil {
		return st, err
	}
	if err := e.loadOpenInputs(ctx, &st); err != nil {
		return st, err
	}
	if err := e.loadAnswerCommands(ctx, &st); err != nil {
		return st, err
	}
	if err := e.loadChangeCommands(ctx, &st); err != nil {
		return st, err
	}
	if err := e.loadPauseCommands(ctx, &st); err != nil {
		return st, err
	}
	if err := e.loadReplan(ctx, &st); err != nil {
		return st, err
	}
	err = e.loadAffected(ctx, &st)
	return st, err
}

// process runs the claimed run until nothing more can be done now. It returns
// without releasing the claim only when a hook simulates a crash or when another
// process took the run over.
func (e *Engine) process(ctx context.Context, runID string, epoch int64) error {
	var seen int64
	originSet := false
	for range 256 {
		st, err := e.load(ctx, runID)
		if errors.Is(err, errPlanUnreadable) && st.Epoch == epoch {
			return e.parkUnreadable(ctx, &st, err)
		}
		if err != nil {
			e.release(ctx, runID, epoch, seen, true, 0)
			return err
		}
		if st.Epoch != epoch {
			return nil // taken over
		}
		if e.cfg.Hooks.NoWatch && hasWatch(&st) {
			// The run was claimed without a plan and planned here, or the claim guard was not there: it is not this engine's to run.
			e.release(ctx, runID, epoch, seen, true, time.Second)
			return nil
		}
		if !originSet { // one origin for the claim, so that its calls are numbered once
			ctx, originSet = withRunUsageOrigin(ctx, &st), true
		}
		seen = st.FactSeq
		progressed, err := e.step(ctx, &st)
		if errors.Is(err, errBudgetSpent) {
			// The next thing the run would do is a model call beyond its budget: it is not made, the run stops and tells the person.
			progressed, err = e.stop(ctx, &st, "budget_spent", fmt.Sprintf("the run used up its %d model calls", e.cfg.MaxModelCalls), stopBudgetSpent)
		}
		var retry *modelRetry
		var later *tryLater
		switch {
		case errors.Is(err, errFenced):
			return nil
		case errors.Is(err, errStale):
			continue // facts arrived: decide again from the fresh state
		case errors.Is(err, ErrCrash):
			return err // the process "died": the lease is left to expire
		case errors.As(err, &retry):
			// Before the shutdown case: the failure is recorded, and a restarted engine keeps the pause.
			e.release(ctx, runID, epoch, seen, true, modelRetryPauses[retry.attempt-1])
			return nil
		case errors.As(err, &later) && ctx.Err() == nil:
			e.giveBack(ctx, runID, epoch, seen, true, later.after, false)
			return later.err
		case ctx.Err() != nil:
			// Shutting down: the claim is given back, so that a restarted engine need not wait for the lease.
			e.release(ctx, runID, epoch, seen, true, 0)
			return err
		case err != nil:
			e.release(ctx, runID, epoch, seen, true, 0)
			return err
		case !progressed:
			e.release(ctx, runID, epoch, seen, false, 0)
			return nil
		}
	}
	e.release(ctx, runID, epoch, seen, true, 0)
	return fmt.Errorf("engine: run %s did not settle in 256 steps", runID)
}

// release gives the claim back. If facts were recorded after the last read, or the
// pass failed, the run is woken again: a fact is never lost. With again, a pause above zero wakes the run
// after it, on the database clock, instead of after retryDelay; only ABANDON claims it earlier while a model
// call is UNKNOWN (see RunOnce).
// It also runs when ctx has ended, within Config.ReleaseTimeout.
func (e *Engine) release(ctx context.Context, runID string, epoch, seenFactSeq int64, again bool, pause time.Duration) {
	e.giveBack(ctx, runID, epoch, seenFactSeq, again, pause, true)
}

// giveBack is release. survived says that the pass did something and the engine lived through it, which ends the count of deaths in a row
// (quarantine.go); a pass that only found that it is too early to try again says nothing about what the try does to an engine.
func (e *Engine) giveBack(ctx context.Context, runID string, epoch, seenFactSeq int64, again bool, pause time.Duration, survived bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.cfg.ReleaseTimeout)
	defer cancel()
	delay := pause.Seconds()
	if again && pause <= 0 {
		delay = e.retryDelay(ctx, runID)
	}
	_, err := e.cfg.DB.ExecContext(ctx, `
		UPDATE robotelos_engine_runs
		SET owner = '', lease_until = NULL, updated_at = now(), crash_streak = CASE WHEN $6 THEN 0 ELSE crash_streak END,
		    wake_at = CASE WHEN status = 'PAUSED' AND $4 AND EXISTS (SELECT 1 FROM robotelos_engine_commands c
		                        WHERE c.run_id = robotelos_engine_runs.run_id AND c.status = 'PENDING'
		                          AND (c.kind = 'ABANDON' OR (robotelos_engine_runs.revisable AND c.kind IN ('REPLAN', 'FACT_CHANGED'))))
		                        -- a stop of a paused run that failed is tried again after the pause, not at once
		                        THEN now() + make_interval(secs => $5)
		                   WHEN status <> 'RUNNING' THEN NULL
		                   WHEN fact_seq <> $3 OR $4 THEN now() + make_interval(secs => $5)
		                   ELSE (SELECT min(`+lastCallSQL("w")+`) FROM robotelos_engine_waits w
		                          WHERE w.run_id = robotelos_engine_runs.run_id AND w.kind IN ('APPROVAL', 'INPUT', 'TIMER') AND w.status = 'OPEN') END
		WHERE run_id = $1 AND epoch = $2`, runID, epoch, seenFactSeq, again, delay, survived)
	if err != nil {
		e.log.Error("engine: release failed; the lease will expire", "run", runID, "error", err)
	}
}

// step does at most one thing and reports whether it did. The next thing to do is
// derived from the committed state alone, never from memory of earlier steps, so a
// crash between any two steps loses nothing.
func (e *Engine) step(ctx context.Context, st *runState) (bool, error) {
	if st.Status != runRunning {
		// A paused run does nothing, except when the person who started it asked to stop it (robotelos/robotelos#291): the stop is applied,
		// which takes the run up again only to end it (applyAbandon). The stop comes first: with a change pending too, the run ends and is
		// never resumed.
		if st.Status == runPaused && st.Abandon != nil && st.Abandon.Status == "PENDING" {
			return true, e.applyAbandon(ctx, st)
		}
		// A run that stopped revisable is taken up again by the change of its plan the person asked for (robotelos/robotelos#293); the
		// claim takes it for exactly this condition. Nothing else is resumed, retried or revised.
		if st.Status == runPaused && st.Revisable && st.Replan != nil {
			return true, e.resumeForChange(ctx, st)
		}
		return false, nil
	}
	// A round whose person left the conversation does nothing more, and says nothing there.
	if left, err := e.starterLeft(ctx, st); err != nil {
		return false, err
	} else if left {
		return true, e.restWithoutStarter(ctx, st)
	}
	// A run that killed the engines that took it does nothing more but say so and pause (R3): what it would do next is what killed them.
	if quarantined(e.cfg.MaxCrashes, st) {
		return e.stop(ctx, st, codeQuarantined, "the run stopped the engine that worked on it several times", stopQuarantined)
	}
	// A person who asked to stop comes before everything the run would do next.
	if st.Abandon != nil {
		return e.abandoning(ctx, st)
	}
	// The report of a run that is stopping comes before anything else: the person is waiting for it,
	// and the Operations that led to the stop must not be looked at again while it is sent.
	for _, o := range orderedOps(st) {
		if strings.HasPrefix(o.Key, stopReportRoot) && (o.State == steps.StateAuthorized || o.State == steps.StateDispatching || o.State == steps.StateUnknown) {
			return true, e.advanceOp(ctx, st, o)
		}
	}
	// A ReAct run is decided by its strategy from here on (ADR 0024).
	if st.Request.Strategy == steps.StrategyReact {
		return e.stepRun(ctx, st)
	}
	// Work that waits because the person said so does nothing new, and a change of its plan waits for it too: the command stays pending
	// (the claim leaves such a run alone until it goes on) and is applied after a resume.
	suspended := false
	if st.GoalID != "" {
		g, err := goals.Load(ctx, e.cfg.DB, st.GoalID)
		if err != nil {
			return false, err
		}
		suspended = g.Status == goals.Suspended
		st.Suspended = suspended
	}
	// A change of the plan comes before the run sends anything new.
	if st.Replan != nil && st.Plan != nil && !suspended {
		return e.replanning(ctx, st)
	}
	// The person's yes or no is decided before anything else is done for the run.
	if len(st.ApprovalCmds) > 0 {
		return true, e.applyApprovalCommand(ctx, st, st.ApprovalCmds[0])
	}
	// So is the person's answer to a step that waits for a value.
	if len(st.AnswerCmds) > 0 {
		return true, e.applyAnswerCommand(ctx, st, st.AnswerCmds[0])
	}
	if len(st.ChangeCmds) > 0 {
		return true, e.applyChangeCommand(ctx, st, st.ChangeCmds[0])
	}
	// So is the wish to wait, or to go on; and a goal that waits does nothing new.
	if len(st.PauseCmds) > 0 {
		return true, e.applyPauseCommand(ctx, st, st.PauseCmds[0])
	}
	if suspended {
		return e.whileSuspended(ctx, st)
	}
	// An Operation that was committed but not finished comes first.
	for _, o := range orderedOps(st) {
		switch o.State {
		case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
			return true, e.advanceOp(ctx, st, o)
		case steps.StateFailed:
			if isProgress(o.Key) {
				continue // a progress line is never worth stopping the work for
			}
			if strings.HasPrefix(o.Key, referPrefix) || strings.HasPrefix(o.Key, endingPrefix) {
				continue // nor is the question which thing is meant: what goes on without an answer is in refer.go and resolve.go
			}
			if st.Plan != nil && strings.HasPrefix(o.Key, "c/") {
				continue // a step of the plan: the tree says what a refusal means, a fallback or the end
			}
			if isAskReport(o.Key) {
				// A question that could not be told is no reason to stop: the run sleeps on it, it is marked untold, and the person's next
				// message carries it (untold.go); unanswered, it lapses as any question does.
				continue
			}
			if strings.HasPrefix(o.Key, "r/") {
				// A report that could not be made cannot be reported: the run stops, and the log says why.
				return false, e.pause(ctx, st, "report_failed", fmt.Sprintf("operation %s failed: %s", o.Key, o.Error))
			}
			return e.stop(ctx, st, "operation_failed", fmt.Sprintf("operation %s failed: %s", o.Key, o.Error), stopInternal)
		}
	}
	// A question that was not answered in time ends the run, as an approval does, and tells the person; the step is not sent with the
	// value the planner put in its place.
	if st.LapsedInputs > 0 {
		return e.stop(ctx, st, "input_expired", "a question was not answered in time", stopExpired)
	}
	for _, until := range st.InputUntil {
		if !until.After(time.Now()) {
			return e.lapseInputs(ctx, st)
		}
	}
	if st.Plan == nil {
		return e.planning(ctx, st)
	}
	goal, err := goals.Load(ctx, e.cfg.DB, st.GoalID)
	if err != nil {
		return false, err
	}
	if goal.Status == goals.Achieved {
		return e.reporting(ctx, st, goal)
	}
	if made, err := e.progress(ctx, st, goal); made || err != nil {
		return made, err
	}
	return e.executing(ctx, st, goal)
}

// orderedOps lists the Operations in a fixed order, so a step is deterministic.
func orderedOps(st *runState) []op {
	keys := make([]string, 0, len(st.Ops))
	for k := range st.Ops {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]op, 0, len(keys))
	for _, k := range keys {
		out = append(out, st.Ops[k])
	}
	return out
}

// ---- planning -----------------------------------------------------------------
// ---- executing ------------------------------------------------------------------

// opKeyFor names the Operation of a step after what the step does (taskplanner.StepIdentity) and not
// after the plan it is in: when the plan is revised, a step that stayed finds its Operation in the
// ledger and is not sent again, and a step that changed is a new Operation. A step that was sent and
// then pinned anew carries its name (taskplanner.Step.OpKey, set by carryOpKeys).
func opKeyFor(p *taskplanner.Plan, nodeKey string) string {
	key := strings.TrimPrefix(nodeKey, "cap:")
	identity := ""
	for _, s := range p.Steps {
		if s.Key == key {
			if s.OpKey != "" {
				return s.OpKey
			}
			identity = taskplanner.StepIdentity(*p, s)
			break
		}
	}
	if identity == "" {
		identity = strings.TrimPrefix(p.Digest, "sha256:")
	}
	return "c/" + identity[:8] + "/" + key
}

// executing evaluates the behavior tree against the committed outcomes. Its intents
// become Operations named after the plan and the node, so evaluating again after a
// crash names the Operation that already exists.
func (e *Engine) executing(ctx context.Context, st *runState, goal goals.Goal) (bool, error) {
	if changed, err := e.settleApprovals(ctx, st); changed || err != nil {
		return changed, err
	}
	if hasTimer(st) {
		if err := e.resolveDueTimers(ctx, st); err != nil {
			return false, err
		}
	}
	if told, err := e.tellRequested(ctx, st, goal.Objective); told || err != nil {
		return told, err
	}
	if reminded, err := e.remindLapsing(ctx, st); reminded || err != nil {
		return reminded, err
	}
	d, err := nextDecision(st)
	if err != nil {
		return false, err
	}
	switch {
	case len(d.Awaits) > 0:
		return e.askAbout(ctx, st, d.Awaits[0])
	case len(d.Inputs) > 0:
		// A step waits for values of the person. The tree holds it back, and, as the tree is a sequence, the steps after it with it;
		// nothing is sent, and the answer wakes the run. The question was opened when the plan was adopted; when the earlier rounds are
		// answered, the person is told what this round asks (rounds.go).
		if step, ok := planStep(st.Plan, d.Inputs[0].StepKey); ok && step.Handoff != nil {
			return e.handOver(ctx, st, step)
		}
		return e.openNextRound(ctx, st)
	case len(d.Intents) > 0:
		in := d.Intents[0] // one at a time: the tree is a sequence
		key := st.current(opKeyFor(st.Plan, in.NodeKey))
		if a, ok := st.Early[key]; ok {
			if ob := observations(st)[in.NodeKey]; !ob.Set {
				return true, e.createOp(ctx, st, op{Key: cycleKey(key+earlySuffix, ob.Cycle), Kind: "capability", Capability: a.read, Input: a.input})
			}
			// The same booking, at the terms of the yes: a new Operation, not a retry.
			sent := st.Ops[key]
			return true, e.createOp(ctx, st, op{Key: key + againSuffix, Kind: "capability", Capability: sent.Capability, Input: sent.Input})
		}
		if p, ok := st.Unanswered[key]; ok {
			return true, e.createOp(ctx, st, op{Key: cycleKey(key+readSuffix, observations(st)[in.NodeKey].Cycle), Kind: "capability", Capability: p.read, Input: p.input})
		}
		if ob, watched := observations(st)[in.NodeKey]; watched {
			key = cycleKey(key, ob.Cycle) // one Operation for each call of a watch
		}
		if in.Branch > 0 {
			// The branches before this one were refused and nothing was done: this is the fallback.
			e.tel.fallback(ctx, in.Capability, in.Branch)
		}
		// An input that is the output of an earlier step is put in now, from what that step recorded.
		input, err := e.resolveBindings(st, in.StepKey, in.Input)
		if err != nil {
			return e.stop(ctx, st, "binding_unresolved", err.Error(), stopInternal)
		}
		if def, ok := e.ends(in.Capability); ok {
			// A step that ends a thing: the engine puts the identifier in (resolve.go).
			if handled, done, err := e.earlierBookingRefusal(ctx, st); handled {
				return done, err
			}
			err = e.createBoundOp(ctx, st, op{Key: key, Kind: "capability", Capability: in.Capability, Input: input}, def, in.StepKey)
			if handled, done, rerr := e.bookingRefusal(ctx, st, key, err); handled {
				return done, rerr
			}
		} else {
			err = e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: in.Capability, Input: input, KeySuffix: onceMoreKey(st, in.StepKey)})
		}
		if errors.Is(err, errSupersedeUnknown) {
			// The same path as any outcome that is not known: the run stops and the person is told; the step is not sent under the old key.
			return e.stopHeld(ctx, st, key, err, key+" is held back: a step that supersedes an earlier one has an unknown outcome")
		}
		return true, err
	case d.Status == behavior.Success:
		facts, err := e.goalFacts(ctx, st.Account, goal.ID)
		if err != nil {
			return false, err
		}
		ev := goals.Evaluate(goal.Criteria, facts)
		achieved, evs, err := goal.Achieve(ev, time.Now().UTC())
		if errors.Is(err, goals.ErrNotSatisfied) && onlyNothingFound(goal.Criteria, ev) {
			return e.stopNothingFound(ctx, st, facts)
		}
		if errors.Is(err, goals.ErrNotSatisfied) {
			// The steps were carried out and what the person asked for was not reached: its own reason (UNMET), not a fault of ours
			// (robotelos/robotelos#293). A run caught mid-stop at a deploy with r/stop/internal reports once more under r/stop/unmet.
			return e.stop(ctx, st, "criteria_unsatisfied", "the plan finished but the goal's criteria are not satisfied", stopUnmet)
		}
		if err != nil {
			return false, err
		}
		err = e.decide(ctx, st, func(tx *sql.Tx) error {
			// What the goal reached and the world can undo before a time was kept with it when each step succeeded (effects.go).
			return goals.Save(ctx, tx, achieved, goal.Revision, evs)
		})
		if err == nil {
			event(ctx, "robotelos.goal.achieved")
		}
		return true, err
	case d.Status == behavior.Failure:
		if why := st.cancelledWait(); why != "" {
			return e.stopWith(ctx, st, strings.ToLower(why), "what was asked for was cancelled meanwhile", why, nil)
		}
		if why, extra := st.earlyStop(); why != "" {
			return e.stopWith(ctx, st, strings.ToLower(why), "the cancel was not sent again", why, extra)
		}
		code, why := "operation_failed", stopRefused
		if end := watchEnd(st); end != "" {
			// A watch that ended without its condition says why, and is not a fault: the horizon passed, or nothing could be seen.
			code, why = end, stopWatchEnded
			switch end {
			case watchUnobservable:
				why = stopUnobservable
			case watchFrozen:
				why = stopFrozen
			case watchMissed:
				why = stopMissed
			case watchUnanswered:
				why = stopUnanswered
			}
			return e.stopWith(ctx, st, code, failedSteps(st), why, nil)
		}
		switch refusedAtFire(st) {
		case codeNotAllowed:
			return e.stopWith(ctx, st, "not_authorized", failedSteps(st), stopNotAllowed, nil)
		case codePolicyUnreadable:
			return e.stopWith(ctx, st, "policy_unreadable", failedSteps(st), stopInternal, nil)
		case codeCapabilityChanged:
			return e.stopWith(ctx, st, "capability_changed", failedSteps(st), stopCapabilityChanged, nil)
		case codeApprovalWithdrawn:
			return e.stopWith(ctx, st, "approval_withdrawn", failedSteps(st), stopApprovalWithdrawn, nil)
		}
		switch declined(st) {
		case "REJECTED":
			code, why = "approval_declined", stopDeclined
		case "EXPIRED":
			code, why = "approval_expired", stopExpired
		case "OTHER":
			code, why = "approval_closed", stopInternal
		}
		// Steps left out after a refusal (robotelos/robotelos#49) are added by stopWith, as for every stop.
		var extra map[string]any
		if why == stopRefused && (e.ownCancelRefused(st) || e.cancelRefusedLater(st)) {
			// The run's own cancel was refused, at once with evidence or by a later reading: the person is told that it was not carried out (design-cancel-with-approval.md, 3.8).
			extra = map[string]any{cancelRefusedKey: true}
		}
		return e.stopWith(ctx, st, code, failedSteps(st), why, extra)
	}
	// Running: an Operation is in flight and its result will wake the run, or a watch waits for its next call and the run sleeps
	// until then.
	return false, e.parkObservations(ctx, st)
}

// nextDecision evaluates the tree of the run's plan against what the ledger and the approvals say of its leaves.
func nextDecision(st *runState) (behavior.Decision, error) {
	tree := behavior.Lower(*st.Plan)
	outcomes := map[string]behavior.Outcome{}
	watching := observations(st)
	for nodeKey, n := range tree.Nodes {
		if n.Kind == behavior.Observe {
			if ob := watching[nodeKey]; ob.Set {
				outcomes[nodeKey] = ob.Outcome
			}
			continue
		}
		if n.Kind != behavior.Capability {
			continue
		}
		if o, ok := st.Ops[st.current(opKeyFor(st.Plan, nodeKey))]; ok {
			if _, ok := st.Early[o.Key]; ok {
				// Not set while a reading is due or the cancel is to be sent again (again.go).
				if ob := watching[nodeKey]; ob.Set && ob.Outcome != behavior.Succeeded {
					outcomes[nodeKey] = ob.Outcome
				} else if why, _ := st.verdict(o.Key); ob.Set && why != earlyResends {
					outcomes[nodeKey] = behavior.Failed
				}
				continue
			}
			switch o.State {
			case steps.StateSucceeded:
				if _, ok := st.Unanswered[o.Key]; ok {
					if outcome, set := requestedOutcome(st, o.Key, watching[nodeKey]); set {
						outcomes[nodeKey] = outcome
					}
					continue
				}
				outcomes[nodeKey] = behavior.Succeeded
			case steps.StateFailed:
				// Only a refusal with evidence lets a set of alternatives go on (issue #46).
				if o.OutcomeCode == codeNotApplied {
					outcomes[nodeKey] = behavior.Refused
				} else {
					outcomes[nodeKey] = behavior.Failed
				}
			default:
				outcomes[nodeKey] = behavior.Started
			}
		}
	}
	approvalOutcomes(st, tree, outcomes)
	return behavior.Next(tree, outcomes)
}

// stopSkipped is the data that every stop report adds (stopData and the report of a dropped outcome), for a goal_task run that went on
// past a refusal (robotelos/robotelos#49), whatever the reason of the stop: the steps passed over so far, so the
// person is told what was not done. It is nil for a run without a plan, a ReAct run, a run with nothing passed over, and when the tree
// cannot be evaluated: the list is never a reason not to send the stop report.
func (e *Engine) stopSkipped(st *runState) map[string]any {
	if st == nil || st.Plan == nil || st.Request.Strategy == steps.StrategyReact {
		return nil
	}
	d, err := nextDecision(st)
	if err != nil || len(d.Skipped) == 0 {
		return nil
	}
	return map[string]any{"skipped": e.skippedOf(st, d.Skipped)}
}

// skippedOf names the skipped steps in the words of their capabilities, in plan order, as the report lists effects.
func (e *Engine) skippedOf(st *runState, keys []string) []map[string]any {
	out := []map[string]any{}
	for _, k := range keys {
		what := k
		for _, s := range st.Plan.Steps {
			if s.Key != k {
				continue
			}
			what = s.Capability
			if def, ok := e.capDef(s.Capability); ok && def.Description != "" {
				what = def.Description
			}
		}
		out = append(out, map[string]any{"step": k, "what": what})
	}
	return out
}

// failedSteps says which steps of the plan were refused, for the reason of a pause. It names the
// operations and what the provider said, in a fixed order.
func failedSteps(st *runState) string {
	var parts []string
	for _, a := range st.Approvals {
		if s := a.state(); s != taskplanner.ApprovalOpen && s != taskplanner.ApprovalApproved && !absentApproval(st, a) {
			parts = append(parts, fmt.Sprintf("approval %s is %s", a.NodeKey, s))
		}
	}
	for _, o := range orderedOps(st) {
		if o.State == steps.StateFailed && strings.HasPrefix(o.Key, "c/") {
			parts = append(parts, fmt.Sprintf("operation %s failed: %s", o.Key, o.Error))
		}
	}
	if len(parts) == 0 {
		return "the plan failed"
	}
	return strings.Join(parts, "; ")
}

// declined says why the approvals of a failed plan stand in its way, if they do: REJECTED when the
// person said no, EXPIRED when they did not answer, OTHER when one was closed by the system, and ""
// when no approval is to blame, which is a refusal of a provider.
func declined(st *runState) string {
	why := ""
	for _, a := range st.Approvals {
		if absentApproval(st, a) {
			continue
		}
		switch a.state() {
		case taskplanner.ApprovalRejected:
			return "REJECTED"
		case taskplanner.ApprovalExpired:
			why = "EXPIRED"
		case taskplanner.ApprovalSuperseded, taskplanner.ApprovalCancelled:
			if why == "" {
				why = "OTHER"
			}
		}
	}
	return why
}

func (e *Engine) goalFacts(ctx context.Context, account, goalID string) (map[string]json.RawMessage, error) {
	rows, err := e.cfg.DB.QueryContext(ctx,
		`SELECT key, value FROM robotelos_facts WHERE account_id = $1 AND scope_kind = 'goal' AND scope_id = $2`, account, goalID)
	if err != nil {
		return nil, fmt.Errorf("engine: read facts of %s: %w", goalID, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("engine: scan fact: %w", err)
		}
		out[k] = v
	}
	return out, rows.Err()
}

// ---- reporting ------------------------------------------------------------------

// reporting tells the user the Goal is achieved, as an Operation like any other, and
// finishes the run once that Operation succeeded.
func (e *Engine) reporting(ctx context.Context, st *runState, goal goals.Goal) (bool, error) {
	key := "r/" + goal.ID + "/achieved"
	if _, ok := st.Ops[key]; !ok {
		sum := sha256.Sum256([]byte(st.ID + "/" + key))
		recorded, err := e.goalFacts(ctx, st.Account, goal.ID)
		if err != nil {
			return false, err
		}
		recorded = e.withoutInternal(st.Plan, st.withoutReplaced(recorded))
		// Where two times the goal found take up the same holder at once, the person is told first (robotelos/robotelos#780). A round of
		// a standing goal tells each entry of its news, and each such overlap, once (news.go, ADR 0056 decision 5).
		found := e.overlaps(st.Plan, recorded)
		recorded, found, toldBefore, err := e.withoutTold(ctx, st, recorded, found)
		if err != nil {
			return false, err
		}
		data := e.toldOf(st, recorded)
		data["objective"] = goal.Objective
		if toldBefore > 0 {
			data["told_before"] = toldBefore
		}
		if len(found.list) > 0 {
			data["overlaps"] = found.list
		}
		if found.more > 0 {
			data["overlaps_more"] = found.more
		}
		if found.unreadable > 0 {
			data["spans_unreadable"] = found.unreadable
		}
		if goal.Follows != "" {
			// The goal does again what an earlier one reached and the world undid (effects.go): the person is told that, once, here.
			data["again"] = true
			if st.Request.Redo != nil {
				stands, err := e.stillStanding(ctx, st)
				if err != nil {
					return false, err
				}
				addStanding(data, stands)
			}
		}
		// No text is written here: the Operation carries what is true, and the message
		// is written from it when it is posted (see goalagent.Reporter).
		// A press has no words: the person's latest words are not made up from the goal, whose objective is data a capability returned.
		facts := []map[string]any{{"id": "f2", "kind": "goal.achieved", "data": st.Affected.addTo(data)}}
		if st.Request.Text != "" {
			facts = append([]map[string]any{{"id": "f1", "kind": "user.message", "data": map[string]any{"text": st.Request.Text}}}, facts...)
		}
		post := map[string]any{
			"conversation_id": st.Conversation, "agent_id": st.Request.AgentID,
			"event_id": "evt_" + hex.EncodeToString(sum[:12]),
			"facts":    facts,
		}
		// What a capability presents is shown beside the words as its widget (ADR 0054), made now so that a retried post posts the same.
		if ws := e.widgetsOf(st, recorded); len(ws) > 0 {
			post["surfaces"] = ws
		}
		in, _ := json.Marshal(post)
		return true, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	}
	// The report succeeded (other states were handled before). What a round told is kept with its end, so a crash keeps both or neither.
	var recorded map[string]json.RawMessage
	// Fixed words said only that the round is done: its news were not told, so they are kept as new for the next round.
	if e.hasNews(st.Plan) && !fixedReport(st.Ops[key]) {
		var err error
		if recorded, err = e.goalFacts(ctx, st.Account, goal.ID); err != nil {
			return false, err
		}
	}
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := e.keepTold(ctx, tx, st, recorded); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'COMPLETED', wake_at = NULL WHERE run_id = $1`, st.ID)
		if err != nil {
			return fmt.Errorf("engine: complete run %s: %w", st.ID, err)
		}
		return nil
	})
	if err == nil {
		e.runEnded(ctx, st, "completed")
	}
	return true, err
}

// pause stops a run that needs a person; it keeps its history and can be resumed
// (ADR 0002: a broken run pauses, it does not fail).
//
// The code names why, in a word from a closed set, for the telemetry: the reason is for a person and
// the log, and can hold a name or a value that the telemetry must not.
func (e *Engine) pause(ctx context.Context, st *runState, code, reason string) error {
	return e.pauseRun(ctx, st, code, reason, false)
}

// pauseRun is pause with the mark of robotelos/robotelos#293: revisable says that the run stopped for a business reason a revised
// plan could take up (revisableStop), and false that it is for an operator. Every pause writes the mark, in its own transaction, so
// a run paused again for another reason never keeps an earlier true. Only stop passes true; every other pause (report_failed,
// unknown_outcome, a stop of the person, a declined or expired approval) is pause and writes false.
func (e *Engine) pauseRun(ctx context.Context, st *runState, code, reason string, revisable bool) error {
	e.log.Warn("run paused", "run", st.ID, "reason", reason, "revisable", revisable)
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'PAUSED', pause_reason = $2, wake_at = NULL, revisable = $3 WHERE run_id = $1`, st.ID, reason, revisable)
		if err != nil {
			return fmt.Errorf("engine: pause run %s: %w", st.ID, err)
		}
		return nil
	})
	if err == nil {
		e.runEnded(ctx, st, "paused")
		if code == stopMaxSteps && st.Request.Strategy == steps.StrategyReact {
			// After the commit, and not in stopReact: a stop that is retried is counted when it is paused.
			e.tel.reactStop(ctx, stopMaxSteps)
		}
		e.tel.paused(ctx, revisable)
		event(ctx, "robotelos.run.paused", obs.KeyReason.String(code))
	}
	return err
}

// ---- commits --------------------------------------------------------------------

// decide commits a decision. It succeeds only if the run still has the epoch, the
// progress version and the fact sequence the decision was computed from; otherwise
// it returns errStale (decide again from fresh state) or errFenced (this process no
// longer owns the run).
func (e *Engine) decide(ctx context.Context, st *runState, fn func(tx *sql.Tx) error) error {
	return e.commit(ctx, st, true, fn)
}

// fenceOnly commits a change that is not a decision (an Operation moves to
// DISPATCHING): only the epoch must still be ours.
func (e *Engine) fenceOnly(ctx context.Context, st *runState, fn func(tx *sql.Tx) error) error {
	return e.commit(ctx, st, false, fn)
}

func (e *Engine) commit(ctx context.Context, st *runState, decision bool, fn func(tx *sql.Tx) error) error {
	tx, err := e.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("engine: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// A lock wait is bounded by the connection default (ROBOTELOS_DB_LOCK_TIMEOUT); one that reaches the bound is a
	// clean failure: nothing was decided, no effect was sent.
	var epoch, progress, facts int64
	if err := tx.QueryRowContext(ctx,
		`SELECT epoch, progress_version, fact_seq FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE`, st.ID).
		Scan(&epoch, &progress, &facts); err != nil {
		return fmt.Errorf("engine: lock run %s: %w", st.ID, pglock.Classify(err))
	}
	if epoch != st.Epoch {
		return errFenced
	}
	if decision && (progress != st.Progress || facts != st.FactSeq) {
		return errStale
	}
	if err := fn(tx); err != nil {
		return err
	}
	if decision {
		if _, err := tx.ExecContext(ctx,
			`UPDATE robotelos_engine_runs SET progress_version = progress_version + 1, updated_at = now() WHERE run_id = $1`, st.ID); err != nil {
			return fmt.Errorf("engine: advance progress of %s: %w", st.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("engine: commit: %w", err)
	}
	return nil
}

// ---- operations -----------------------------------------------------------------

// createOp commits the intent: the Operation exists in state AUTHORIZED before
// anything is sent. A second create of the same key changes nothing.
func (e *Engine) createOp(ctx context.Context, st *runState, o op) error {
	if e.overBudget(st, o) {
		return errBudgetSpent
	}
	err := e.decide(ctx, st, func(tx *sql.Tx) error { return e.insertOp(ctx, tx, st, o) })
	if err != nil {
		return err
	}
	if h := e.cfg.Hooks.AfterIntent; h != nil {
		return h(o.Key)
	}
	return nil
}

// idemKeyFor is the key the provider is sent for an Operation. A step of a capability (opKeyFor, "c/...") names what it does and
// nothing of its run, so in one conversation the same step with the same input is one Operation for the provider: when the person asks
// for the same thing again in a new run, the provider sees the key it already knows and does not book twice, unless they said yes to doing
// it once more, which gives the step a key of its own (onceMoreKey, robotelos/robotelos#56). The digest of the input
// that is sent is part of the key, because a step may take a value from an earlier step that is another in a later run: a changed
// input is another booking. Any other Operation (a model call, the report) belongs to its run.
//
// The conversation part is the lineage root (runState.Lineage), so the segments of a rollover share it; without a rollover the root is the
// conversation id, and the key is the one it always was.
func idemKeyFor(st *runState, opKey, digest string) string {
	if st.Conversation != "" && strings.HasPrefix(opKey, "c/") {
		hex12 := strings.TrimPrefix(digest, "sha256:")
		return st.lineage() + "/" + opKey + "/" + hex12[:min(12, len(hex12))]
	}
	return st.ID + "/" + opKey
}

// lineage is the lineage root of the run's conversation: the stored root, or the conversation id for a run that has none.
func (st *runState) lineage() string {
	if st.Lineage != "" {
		return st.Lineage
	}
	return st.Conversation
}

// insertOp writes the intent of an Operation, in the transaction of the decision that makes it.
func (e *Engine) insertOp(ctx context.Context, tx *sql.Tx, st *runState, o op) error {
	sum := sha256.Sum256(o.Input)
	o.Digest = "sha256:" + hex.EncodeToString(sum[:])
	o.IdemKey = idemKeyFor(st, o.Key, o.Digest)
	if o.Kind == "capability" && st.Conversation != "" && strings.HasPrefix(o.Key, "c/") {
		released, err := e.releasedKey(ctx, tx, st, o)
		if err != nil {
			return err
		}
		undone, err := e.undoneKey(ctx, tx, st, o)
		if err != nil {
			return err
		}
		o.IdemKey += released + undone
	}
	o.IdemKey += o.KeySuffix
	_, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'AUTHORIZED')
		ON CONFLICT (run_id, op_key) DO NOTHING`,
		st.ID, o.Key, st.Account, o.Kind, o.Capability, string(o.Input), o.Digest, o.IdemKey)
	if err != nil {
		return fmt.Errorf("record the operation: %w", err)
	}
	return nil
}

func callFor(st *runState, o op, attempt int) Call {
	return Call{RunID: st.ID, ConversationID: st.Request.ConversationID, AccountID: st.Account, OpKey: o.Key, Capability: o.Capability, Input: o.Input, IdempotencyKey: o.IdemKey, Attempt: attempt, Principal: st.Request.Origin.Principal}
}

// advanceOp moves an unfinished Operation one step.
func (e *Engine) advanceOp(ctx context.Context, st *runState, o op) error {
	switch o.State {
	case steps.StateAuthorized:
		if staleReminder(st, o.Key) {
			return e.setState(ctx, st, o, steps.StateCancelled, "")
		}
		return e.dispatch(ctx, st, o)
	case steps.StateDispatching:
		// Dispatched by an earlier epoch: its outcome is not known. A model call has
		// no effect, so it is simply asked again; a capability may have taken effect.
		if o.Kind == "model" {
			return e.retryOrFail(ctx, st, o)
		}
		if err := e.setState(ctx, st, o, steps.StateUnknown, ""); err != nil {
			return err
		}
		o.State = steps.StateUnknown
		return e.reconcile(ctx, st, o)
	case steps.StateUnknown:
		if o.Kind == "model" {
			return e.retryOrFail(ctx, st, o)
		}
		return e.reconcile(ctx, st, o)
	}
	return nil
}

// setState changes the state of an Operation that this process decided on from o. It
// applies only if the Operation still has the state and the attempt o was loaded with: a
// result recorded meanwhile (record is a fact and not fenced) or another attempt makes the
// decision stale, and errStale makes process read the run again.
func (e *Engine) setState(ctx context.Context, st *runState, o op, state steps.OpState, errText string) error {
	err := e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_operations SET state = $3, error = $4, updated_at = now()
			WHERE run_id = $1 AND op_key = $2 AND state = $5 AND attempt = $6`,
			st.ID, o.Key, state, errText, o.State, o.Attempt)
		if err != nil {
			return fmt.Errorf("update the operation state: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("update the operation state: %w", err)
		} else if n == 0 {
			return errStale
		}
		// A report that asks and gives up leaves its questions untold, in this commit: the run sleeps on them, and the person's next
		// message carries them (untold.go).
		if state == steps.StateFailed && isAskReport(o.Key) {
			return markUntold(ctx, tx, st.ID, o.Key)
		}
		return nil
	})
	if err == nil && (state == steps.StateFailed || state == steps.StateUnknown || state == steps.StateCancelled) {
		e.tel.operation(ctx, o.Capability, strings.ToLower(string(state)))
		e.tel.toolCall(ctx, o.Capability, state, nil)
	}
	return err
}

func (e *Engine) retryOrFail(ctx context.Context, st *runState, o op) error {
	if o.Attempt >= maxModelAttempts {
		return e.setState(ctx, st, o, steps.StateFailed, "the model did not answer after several attempts")
	}
	return e.setState(ctx, st, o, steps.StateAuthorized, "")
}

// markDispatching moves an AUTHORIZED Operation to DISPATCHING and counts the attempt, in a commit
// fenced by the epoch, so a process that lost the run cannot send. It returns the attempt. An
// Operation that is no longer AUTHORIZED was sent or settled since it was read: errStale.
func (e *Engine) markDispatching(ctx context.Context, st *runState, o op) (int, error) {
	return e.markDispatchingGated(ctx, st, o, taskplanner.Ruling{}, nil)
}

// markDispatchingGated is markDispatching with a last check inside the same commit: when gate answers a code, nothing is marked and the
// code is returned as a refusal. A check made here is serialised with whatever it locks, so a change that commits first is seen.
func (e *Engine) markDispatchingGated(ctx context.Context, st *runState, o op, ruling taskplanner.Ruling, gate func(tx *sql.Tx) (string, error)) (int, error) {
	attempt := o.Attempt + 1
	err := e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
		if gate != nil {
			code, gerr := gate(tx)
			if gerr != nil {
				return gerr
			}
			if code != "" {
				return &refusal{code: code}
			}
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_operations
			SET state = 'DISPATCHING', attempt = $3, dispatch_epoch = $4, updated_at = now(),
			    policy_rule = CASE WHEN $5 = '' THEN policy_rule ELSE $5 END, policy_version = CASE WHEN $5 = '' THEN policy_version ELSE $6 END
			WHERE run_id = $1 AND op_key = $2 AND state = 'AUTHORIZED'`, st.ID, o.Key, attempt, st.Epoch, ruling.Rule, ruling.Version)
		if err != nil {
			return fmt.Errorf("mark the operation dispatching: %w", err)
		}
		// The Operation is no longer AUTHORIZED: it was sent or settled since it was read, so it is
		// not sent again from this read.
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("mark the operation dispatching: %w", err)
		} else if n == 0 {
			return errStale
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return attempt, nil
}

// dispatch sends an AUTHORIZED Operation. The state moves to DISPATCHING and the
// attempt is counted before the call, in a commit fenced by the epoch, so a process
// that lost the run cannot send; the result is recorded after the call.
func (e *Engine) dispatch(ctx context.Context, st *runState, o op) error {
	if def, ok := e.capDef(o.Capability); ok && o.Attempt > 0 && lacksYes(st, o, def) {
		// It was sent before its capability asked for a yes, so nobody can say that nothing was done: reconcile looks for evidence and
		// does not send it again.
		return e.setState(ctx, st, o, steps.StateUnknown, "sent before the capability asked for a yes")
	}
	sender := e.carrierOf(ctx, st, o)
	code, ruling, err := e.fireGate(ctx, st, o, sender)
	if err != nil {
		return err
	}
	if (code == codeNotAllowed || code == codePolicyUnreadable) && o.Attempt > 0 {
		if def, ok := e.capDef(o.Capability); !ok || def.Kind != taskplanner.KindQuery {
			// It was sent before and its outcome is open, so a refusal now does not say that nothing was done (ADR 0029 decision 4):
			// reconcile looks for evidence and does not send it again.
			return e.setState(ctx, st, o, steps.StateUnknown, "sent before the policy refused it")
		}
	}
	if code != "" {
		return e.refuseUnsent(ctx, st, o, code, ruling)
	}
	attempt, err := e.markDispatchingGated(ctx, st, o, ruling, e.lastGate(st, o))
	if refused, ok := errors.AsType[*refusal](err); ok {
		return e.refuseUnsent(ctx, st, o, refused.code, ruling)
	}
	if err != nil {
		return err
	}
	if o.Capability == steps.CapModelStep {
		// A ReAct model step is asked only by dispatchStep: it is never sent to the planner. Failed
		// for good, after the mark, so that the run is not released to try it again forever.
		_, endSpan := e.tel.startOperation(ctx, st.ID, o, attempt)
		endSpan("failed", errModelStepToPlanner)
		return e.record(ctx, st, o, attempt, nil, errModelStepToPlanner, true)
	}
	if o.Kind == "model" {
		kind := "plan"
		switch o.Key {
		case selectionKey:
			kind = "select"
		case rhythmKey:
			kind = "rhythm"
		default:
			if strings.HasPrefix(o.Key, referPrefix) || strings.HasPrefix(o.Key, endingPrefix) {
				kind = "refer"
			}
		}
		return e.sendMarked(ctx, st, o, attempt, func(callCtx context.Context) (json.RawMessage, bool, error) {
			mr := ModelRequest{Kind: kind, Input: o.Input}
			if e.cfg.Agents != nil && st.Request.AgentID != "" {
				agent, aerr := e.admitForPlanner(callCtx, st)
				if aerr != nil {
					return nil, false, aerr
				}
				mr.Agent = agent
			}
			modelCtx, cancelModel := context.WithTimeout(callCtx, e.cfg.ModelTimeout)
			defer cancelModel()
			result, err := e.cfg.Model.Complete(modelCtx, mr)
			// A limit of the account or the member is an answer, not a fault to try again: asking again is refused again.
			return result, errors.Is(err, usage.ErrLimitReached), e.modelError(ctx, callCtx, modelCtx, err)
		}, e.recordModelCall)
	}
	p, ok := e.cfg.Providers[o.Capability]
	if !ok {
		return e.record(ctx, st, o, attempt, nil, fmt.Errorf("no provider for %s", o.Capability), true)
	}
	call := callFor(st, o, attempt)
	every, share := e.shareable(st, o)
	return e.sendMarked(ctx, st, o, attempt, func(callCtx context.Context) (json.RawMessage, bool, error) {
		if e.toolCarried(o.Capability) {
			if errors.Is(sender.err, errNotPinned) {
				// Nothing was sent: the release of the run does not pin the capability, or the agent is not available.
				return nil, false, &notSent{err: sender.err}
			}
			if sender.err != nil {
				// The release could not be read. Nothing was sent, and that is no answer: the Operation is asked again like a lost answer.
				return nil, false, sender.err
			}
			call.Carried = sender.carried
		}
		if share {
			// One reading of a source per window serves every watch of the same input (share.go).
			if result, ok, err := e.sharedReading(callCtx, st, o, attempt, every); err != nil || ok {
				return result, false, err
			}
		}
		if typed, ok := p.(OutcomeProvider); ok {
			outcome, providerErr := typed.InvokeOutcome(callCtx, call)
			result, state, reason := interpretOutcome(outcome, providerErr)
			refused, err := typedOutcomeError(state, reason)
			if err == nil {
				result, err = e.told(callCtx, st, o.Capability, result)
			}
			return result, refused, err
		}
		// Compatibility path for existing synchronous capabilities. A
		// successful legacy return is treated as the adapter's applied
		// receipt; new effectful adapters should implement OutcomeProvider.
		result, err := p.Invoke(callCtx, call)
		if err == nil {
			result, err = e.told(callCtx, st, o.Capability, result)
		}
		return result, false, err
	}, e.record)
}

// record writes an Operation's outcome. It is a fact: it is recorded whatever the
// epoch, against the attempt that produced it, and it bumps the run's fact sequence
// so that any decision computed before it is discarded.
func (e *Engine) record(ctx context.Context, st *runState, o op, attempt int, result json.RawMessage, callErr error, permanent bool) error {
	return e.recordOutcome(ctx, st, o, attempt, result, callErr, permanent, callErr != nil && permanent && errors.Is(callErr, ErrRefused))
}

// recordOutcome is record with the refusal said explicitly: a refusal (the provider said NOT_APPLIED,
// or a legacy provider wrapped ErrRefused) is recorded with codeNotApplied. Not every permanent failure
// is one: no provider, a model step sent to the planner, or a call that was never sent stay without
// a code, and so do not hand a set of alternatives to its next branch.
func (e *Engine) recordOutcome(ctx context.Context, st *runState, o op, attempt int, result json.RawMessage, callErr error, permanent, refusal bool) error {
	state, errText, code := steps.StateSucceeded, "", ""
	switch {
	case callErr != nil && permanent:
		state, errText = steps.StateFailed, callErr.Error()
		if refusal {
			code = codeNotApplied
		}
	case callErr != nil:
		// The call returned an error, so whether it took effect is not known.
		state, errText = steps.StateUnknown, callErr.Error()
		if errors.Is(callErr, ErrUnreadable) {
			// The provider read the answer and it does not fit: the same end as a result the engine cannot read.
			code = codeResultUnreadable
		}
	}
	var facts map[string]json.RawMessage
	if state == steps.StateSucceeded && o.Kind == "capability" && st.Plan != nil {
		var err error
		if facts, err = factsFor(st.Plan, o, result); err != nil {
			// The provider said it was done and the result cannot be read: the effect may exist, so
			// this is not a failure. It is recorded UNKNOWN and returns; the next pass reads it fresh
			// and stops the run uncertain (reconcile), without asking or sending again.
			state, errText, code = steps.StateUnknown, err.Error(), codeResultUnreadable
		}
	}
	return e.recordTx(ctx, st, o, attempt, state, errText, result, facts, code)
}

// recordOnceCalls counts the attempts of recordOnce; the lock-order test reads it.
var recordOnceCalls atomic.Int64

const (
	recordAttempts = 3
	recordBackoff  = 50 * time.Millisecond // doubled after each failed attempt: 50 ms, then 100 ms
)

// recordTx writes the outcome of an Operation after its external call. code is the outcome code; an empty code keeps
// the one already stored, so a later settlement (an abandonment's lookup) does not erase the evidence. A result is
// stored only for SUCCEEDED: an unreadable result is not kept, and has no digest. The pool carries a lock bound, so a wait for
// the run row can end in 55P03 (or in 40P01 when another transaction locks in another order); the write is then tried
// again, up to recordAttempts times, on the context the caller passed (it is not detached here). When the attempts
// are used up the error is returned, and the Operation stays DISPATCHING: a model Operation goes back to AUTHORIZED
// through retryOrFail (the model is asked again), a capability goes DISPATCHING -> UNKNOWN and reconcile decides.
// The wait for the recording is bounded, at about recordAttempts times the lock bound, where it was unbounded.
func (e *Engine) recordTx(ctx context.Context, st *runState, o op, attempt int, state steps.OpState, errText string, result json.RawMessage, facts map[string]json.RawMessage, code string) error {
	var err error
	backoff := recordBackoff
	for i := range recordAttempts {
		if i > 0 {
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return fmt.Errorf("engine: record %s: %w", o.Key, errors.Join(ctx.Err(), err))
			}
			backoff *= 2
		}
		if err = e.recordOnce(ctx, st, o, attempt, state, errText, result, facts, code); err == nil {
			return nil
		}
		if !retryableRecord(err) {
			return err
		}
	}
	return pglock.Classify(err)
}

// retryableRecord is true for a lock timeout (55P03) and for a deadlock (40P01).
func retryableRecord(err error) bool {
	if errors.Is(pglock.Classify(err), pglock.ErrLockTimeout) {
		return true
	}
	pe, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pe.Code == "40P01"
}

// recordOnce is one attempt. It locks the run row first and the Operation row second, the order of commit and
// markDispatching, so that two transactions cannot wait for each other.
func (e *Engine) recordOnce(ctx context.Context, st *runState, o op, attempt int, state steps.OpState, errText string, result json.RawMessage, facts map[string]json.RawMessage, code string) error {
	recordOnceCalls.Add(1)
	tx, err := e.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("engine: begin record: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The run row first. A record that finds the Operation already recorded rolls this back, so a stale record bumps
	// no fact sequence and wakes no run.
	if _, err := tx.ExecContext(ctx,
		`UPDATE robotelos_engine_runs SET fact_seq = fact_seq + 1, wake_at = now(), updated_at = now() WHERE run_id = $1`, st.ID); err != nil {
		return fmt.Errorf("engine: wake %s: %w", st.ID, err)
	}
	var resultArg any
	digest := ""
	if state == steps.StateSucceeded {
		resultArg = string(result)
		sum := sha256.Sum256(result)
		digest = "sha256:" + hex.EncodeToString(sum[:])
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_operations
		SET state = $4, result = $5, result_digest = NULLIF($6, ''), error = $7,
		    outcome_code = coalesce(NULLIF($8, ''), outcome_code), updated_at = now()
		WHERE run_id = $1 AND op_key = $2 AND attempt = $3 AND state IN ('DISPATCHING', 'UNKNOWN')`,
		st.ID, o.Key, attempt, state, resultArg, digest, errText, code)
	if err != nil {
		return fmt.Errorf("engine: record %s: %w", o.Key, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // already recorded, or a newer attempt owns the Operation; the deferred rollback undoes the wake
	}
	// A result that comes after the person stopped the run is a late result: it stays in the
	// ledger, and it changes no fact of the goal.
	var abandoned bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM robotelos_engine_commands WHERE run_id = $1 AND kind = 'ABANDON' AND status = 'APPLIED')`, st.ID).Scan(&abandoned); err != nil {
		return fmt.Errorf("engine: look for an abandonment of %s: %w", st.ID, err)
	}
	if abandoned {
		facts = nil
		// What a result that became known only now made stands against the person's word (leftover.go).
		if state == steps.StateSucceeded && o.Kind == "capability" {
			if _, err := tx.ExecContext(ctx,
				`UPDATE robotelos_engine_operations SET error = $3 WHERE run_id = $1 AND op_key = $2`, st.ID, o.Key, foundAfterStop); err != nil {
				return fmt.Errorf("engine: mark %s as found after the stop: %w", o.Key, err)
			}
		}
		// A run that paused for lack of evidence about this effect can now be finished: the
		// person is told what stayed, and the run ends.
		if _, err := tx.ExecContext(ctx,
			`UPDATE robotelos_engine_runs SET status = 'RUNNING', pause_reason = '', revisable = false WHERE run_id = $1 AND status = 'PAUSED'`, st.ID); err != nil {
			return fmt.Errorf("engine: resume %s: %w", st.ID, err)
		}
	}
	for name, v := range facts {
		if v == nil { // nothing is written for it, unless an earlier reading did; the engine's role may not delete a fact
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_facts SET value = 'null', source = $4, recorded_at = now()
				 WHERE account_id = $1 AND scope_kind = 'goal' AND scope_id = $2 AND key = $3`, st.Account, st.GoalID, name, st.ID+"/"+o.Key); err != nil {
				return fmt.Errorf("engine: empty fact %s: %w", name, err)
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source)
			VALUES ($1, 'goal', $2, $3, $4, $5)
			ON CONFLICT (account_id, scope_kind, scope_id, key)
			DO UPDATE SET value = EXCLUDED.value, source = EXCLUDED.source, recorded_at = now()`,
			st.Account, st.GoalID, name, string(v), st.ID+"/"+o.Key); err != nil {
			return fmt.Errorf("engine: record fact %s: %w", name, err)
		}
	}
	if state == steps.StateSucceeded {
		if err := e.keepThing(ctx, tx, st, o, result); err != nil {
			return err
		}
		if err := e.keepTelling(ctx, tx, st, o, result); err != nil {
			return err
		}
		if err := e.closeEffects(ctx, tx, st, o, result); err != nil {
			return err
		}
		if err := e.endTelling(ctx, tx, st, o, result); err != nil {
			return err
		}
		if o.Kind == "capability" && st.GoalID != "" {
			if err := e.keepEffect(ctx, tx, st, st.GoalID, o, result); err != nil {
				return err
			}
		}
		if o.Kind == "capability" && st.Plan != nil {
			if err := e.settleRequest(ctx, tx, st, o, result); err != nil {
				return err
			}
		}
	}
	// A report that asks and was posted told its questions; one that failed for good left them untold (untold.go).
	if isAskReport(o.Key) && o.Capability == ReportCapability {
		mark := markAskTold
		if state == steps.StateFailed {
			mark = markUntold
		}
		if state != steps.StateUnknown {
			if err := mark(ctx, tx, st.ID, o.Key); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("engine: commit record: %w", err)
	}
	e.tel.operation(ctx, o.Capability, strings.ToLower(string(state)))
	e.tel.toolCall(ctx, o.Capability, state, result)
	if abandoned {
		e.tel.lateResult(ctx, o.Capability)
	}
	return nil
}

// factsFor turns the result of a plan step into the facts the plan said it produces. An optional output that the result leaves out is a fact
// without a value: what an earlier reading recorded for it is no longer true.
func factsFor(p *taskplanner.Plan, o op, result json.RawMessage) (map[string]json.RawMessage, error) {
	if p == nil { // planless and stop reports are Operations of a run that has no plan
		return nil, nil
	}
	for _, s := range p.Steps {
		// A reading of a request says what the step produces, as the step's own result does (later.go).
		if opKeyFor(p, "cap:"+s.Key) != stepOpKey(o.Key) || len(s.Produces) == 0 {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(result, &fields); err != nil {
			return nil, fmt.Errorf("the result of %s is not an object", o.Capability)
		}
		out := map[string]json.RawMessage{}
		for fact, field := range s.Produces {
			v, ok := fields[field]
			if !ok && !slices.Contains(s.OptionalOutputs, field) {
				return nil, fmt.Errorf("the result of %s has no field %q", o.Capability, field)
			}
			out[fact] = v
		}
		// A branch of a set whose branches promise different things says that the set is satisfied
		// when its own capability's promise holds: the Goal reads that, and not what one means returned.
		if s.Satisfies != "" && s.SatisfiedWhen != nil {
			if promiseHolds(*s.SatisfiedWhen, fields) {
				out[s.Satisfies+".satisfied"] = json.RawMessage(`true`)
			}
		}
		return out, nil
	}
	return nil, nil
}

// promiseHolds says whether the result shows what the capability promised, by the same comparison
// that the Goal's criteria use.
func promiseHolds(o taskplanner.Outcome, fields map[string]json.RawMessage) bool {
	c := goals.Criterion{Key: "promise", Fact: "result", Op: o.Op, Value: o.Value}
	v, ok := fields[o.Field]
	if !ok {
		return false
	}
	return goals.Evaluate([]goals.Criterion{c}, map[string]json.RawMessage{"result": v}).Satisfied()
}

// reconcile resolves an UNKNOWN capability Operation by evidence. If the provider
// has a record under the idempotency key, that is the result. If it has none and
// the capability is retry-safe, the Operation is asked again under the same key. If
// it has none and the capability is not retry-safe, only a person can decide.
func (e *Engine) reconcile(ctx context.Context, st *runState, o op) error {
	if o.OutcomeCode == codeResultUnreadable {
		// The provider said it was done and its result could not be read: it is neither looked up
		// nor sent again. Only a person can decide; the stop is built from this fresh read.
		_, err := e.stopUncertainRun(ctx, st, o.Key+" was reported done and its result cannot be read")
		return err
	}
	p, ok := e.cfg.Providers[o.Capability]
	if !ok {
		return e.setState(ctx, st, o, steps.StateFailed, "no provider to ask for evidence")
	}
	var result json.RawMessage
	var found bool
	var err error
	if typed, ok := p.(OutcomeProvider); ok {
		outcome, evidenceFound, lookupErr := typed.LookupOutcome(ctx, callFor(st, o, o.Attempt))
		found, err = evidenceFound, lookupErr
		if found {
			var reason string
			var state steps.OpState
			result, state, reason = interpretOutcome(outcome, lookupErr)
			switch state {
			case steps.StateSucceeded:
				if result, err = e.told(ctx, st, o.Capability, result); err != nil {
					return e.lookupFailed(ctx, st, o, err)
				}
				facts, ferr := factsFor(st.Plan, o, result)
				if ferr != nil {
					return e.recordTx(ctx, st, o, o.Attempt, steps.StateUnknown, ferr.Error(), nil, nil, codeResultUnreadable)
				}
				return e.recordTx(ctx, st, o, o.Attempt, steps.StateSucceeded, "", result, facts, "")
			case steps.StateFailed:
				// Evidence that nothing was done, found after a crash: it is the same refusal as at the call.
				return e.recordTx(ctx, st, o, o.Attempt, steps.StateFailed, reason, nil, nil, codeNotApplied)
			default:
				if err := e.setState(ctx, st, o, steps.StateUnknown, reason); err != nil {
					return err
				}
				_, err := e.stopUncertainRun(ctx, st, fmt.Sprintf("the outcome of %s is unknown and the provider has no conclusive evidence", o.Key))
				return err
			}
		}
	} else {
		result, found, err = e.lookup(ctx, st, p, o, o.Attempt)
	}
	if err != nil {
		return e.lookupFailed(ctx, st, o, err)
	}
	if found {
		facts, ferr := factsFor(st.Plan, o, result)
		if ferr != nil {
			return e.recordTx(ctx, st, o, o.Attempt, steps.StateUnknown, ferr.Error(), nil, nil, codeResultUnreadable)
		}
		return e.recordTx(ctx, st, o, o.Attempt, steps.StateSucceeded, "", result, facts, "")
	}
	def, known := e.capDef(o.Capability)
	if known && def.RetrySafe && (isWatchCycle(o) || (e.toolCarried(o.Capability) && def.Kind == taskplanner.KindQuery)) && o.Attempt >= maxReadAttempts {
		// A read of a watch whose answer was lost again and again. It only reads, so nothing was done: the cycle fails, and the watch
		// counts it (three in a row end it as unobservable). Without this a source that loses every answer is called without bound.
		return e.recordTx(ctx, st, o, o.Attempt, steps.StateFailed, fmt.Sprintf("the answer was lost %d times", o.Attempt), nil, nil, codeNotApplied)
	}
	if known && lacksYes(st, o, def) {
		// Sent before its capability asked for a yes: it is not sent again without one, and nothing shows that it did nothing.
		_, err = e.stopUncertainRun(ctx, st, fmt.Sprintf("the outcome of %s is unknown and nobody said yes to sending it again", o.Key))
		return err
	}
	if known && asksPolicy(st, o) && def.Kind != taskplanner.KindQuery {
		code, _, err := e.fireGate(ctx, st, o, e.carrierOf(ctx, st, o))
		if err != nil {
			return err
		}
		if code == codeNotAllowed || code == codePolicyUnreadable {
			// It is not sent again without a permission, and nothing shows that it did nothing.
			_, err = e.stopUncertainRun(ctx, st, fmt.Sprintf("the outcome of %s is unknown and the policy does not allow sending it again", o.Key))
			return err
		}
	}
	if known && def.RetrySafe {
		if (o.Capability == ReportCapability || o.Capability == ProgressCapability) && o.Attempt >= MaxReportAttempts {
			return e.setState(ctx, st, o, steps.StateFailed, fmt.Sprintf("given up after %d tries: %s", o.Attempt, o.Error))
		}
		if pause := resendPause(o); pause > 0 {
			if told, err := e.tellUnclear(ctx, st, o); told || err != nil {
				return err
			}
			return &tryLater{after: pause}
		}
		return e.setState(ctx, st, o, steps.StateAuthorized, "")
	}
	_, err = e.stopUncertainRun(ctx, st, fmt.Sprintf("the outcome of %s is unknown and it cannot safely be repeated", o.Key))
	return err
}

func (e *Engine) capDef(id string) (taskplanner.CapabilityDef, bool) {
	if id == ReportCapability || id == ProgressCapability {
		return taskplanner.CapabilityDef{ID: id, Version: "1", RetrySafe: true}, true
	}
	return e.cfg.Catalog.Lookup(id)
}

// retryDelay is how long a run that failed in this pass waits before the next: a second after the first failure, twice as long after each
// further try of the same Operation, and never more than half a minute. A failing run is not spun on.
func (e *Engine) retryDelay(ctx context.Context, runID string) float64 {
	var attempts int
	if err := e.cfg.DB.QueryRowContext(ctx, `
		SELECT coalesce(max(attempt), 0) FROM robotelos_engine_operations
		WHERE run_id = $1 AND state IN ('AUTHORIZED', 'DISPATCHING', 'UNKNOWN')`, runID).Scan(&attempts); err != nil || attempts < 2 {
		return 1
	}
	return min(30, float64(int(1)<<min(attempts-1, 5)))
}

// admitForPlanner admits the agent of a planner call. Nothing was sent when it fails: the agent is not available to
// this conversation, which is an answer and not an unknown. A release of the react strategy is never planned by
// the goal path (ADR 0020, decision 3): with the process option on the admission carries it, so it is refused here
// instead of reaching a planner that ignores the strategy.
func (e *Engine) admitForPlanner(ctx context.Context, st *runState) (*Agent, error) {
	agent, err := e.cfg.Agents.Admit(ctx, st.Account, st.Request.AgentID, st.Conversation, st.Request.Origin)
	if err != nil {
		return nil, &notSent{err: fmt.Errorf("admit the agent: %w", err)}
	}
	if agent.Strategy == steps.StrategyReact {
		return nil, &notSent{err: fmt.Errorf("admit the agent: %w: the goal path does not run a react release", ErrRefused)}
	}
	return &agent, nil
}
