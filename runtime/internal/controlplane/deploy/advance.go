// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// AdvanceInput asks to move a canary on by one step now.
type AdvanceInput struct {
	AgentID     string
	Environment string
	// ExpectedGeneration, when set, must still be current.
	ExpectedGeneration *int64
}

// AdvanceResult reports one AdvanceDue pass.
type AdvanceResult struct {
	// Found is how many rollouts looked due when the pass began.
	Found int
	// Advanced is how many of them this pass moved on (one step, or the last step completing).
	Advanced int
}

// systemActor is the actor of a change the platform makes by itself along steps a person declared.
func systemActor(accountID string) core.Actor { return core.Actor{AccountID: accountID} }

// dueNow reports whether the current step of a canary has run its pause. A step without a pause
// waits for a person, and a paused rollout waits for a person to resume it.
func dueNow(a Active, now time.Time) bool {
	if !a.hasCandidate() || a.Strategy.Type != StrategyCanary || a.Paused || a.CurrentStep >= len(a.Strategy.Steps) {
		return false
	}
	pause := a.Strategy.Steps[a.CurrentStep].Pause
	return pause > 0 && !now.Before(a.StepStartedAt.Add(pause))
}

// AdvanceDue moves every canary whose current step has run its pause on to the next step, and
// completes one whose last step has run its pause: the candidate becomes the stable version. It
// runs as robotelos_control across accounts and is safe to run in several replicas at once: each
// step is taken under the target's lock against the generation the pass saw, so two workers
// never take the same step. now is the clock of the caller.
//
// A step is only taken along what was applied: the steps were declared by someone with the
// deploy permission and, in a gated environment, approved with the promotion that carried them.
func AdvanceDue(ctx context.Context, pool *pgxpool.Pool, now time.Time, limit int) (AdvanceResult, error) {
	type target struct{ account, agent, envID, envName string }
	rows, err := pool.Query(ctx, `SELECT account_id::text, agent_id::text, environment_id::text, environment_name FROM agent_rollouts
		WHERE candidate_release_id IS NOT NULL AND strategy = 'canary' AND NOT paused AND state = 'ACTIVE'
		  AND COALESCE((steps -> current_step ->> 'pauseSeconds')::bigint, 0) > 0
		  AND step_started_at + make_interval(secs => (steps -> current_step ->> 'pauseSeconds')::bigint) <= $1
		ORDER BY step_started_at LIMIT $2`, now, limit)
	if err != nil {
		return AdvanceResult{}, fmt.Errorf("find due steps: %w", err)
	}
	var due []target
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.account, &t.agent, &t.envID, &t.envName); err != nil {
			rows.Close()
			return AdvanceResult{}, fmt.Errorf("read due step: %w", err)
		}
		due = append(due, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return AdvanceResult{}, fmt.Errorf("find due steps: %w", err)
	}
	res := AdvanceResult{Found: len(due)}
	// One rollout that cannot be advanced is reported and skipped; it never holds the others back.
	var errs []error
	for _, t := range due {
		done, err := advanceOne(ctx, pool, t.account, t.agent, envRow{id: t.envID, name: t.envName}, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("advance %s in %s: %w", t.agent, t.envName, err))
			continue
		}
		if done {
			res.Advanced++
		}
	}
	return res, errors.Join(errs...)
}

func advanceOne(ctx context.Context, pool *pgxpool.Pool, account, agent string, env envRow, now time.Time) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin advance: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The target lock wait is bounded by the pool default (ROBOTELOS_DB_LOCK_TIMEOUT).
	done, err := advanceTx(ctx, tx, systemActor(account), agent, env, advanceMode{now: now}, nil)
	if err != nil {
		return false, pglock.Classify(err)
	}
	if !done {
		return false, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit advance: %w", err)
	}
	return true, nil
}

type advanceMode struct {
	now time.Time
	// force moves on whether or not the pause ran: a person said so. It is refused for a paused
	// rollout and for anything but a canary.
	force bool
}

// advanceTx takes the next step of the canary of an agent in an environment, or completes it. It
// returns false when there is nothing to do now (already taken by someone else, or not due). A
// forced advance that cannot be taken is an error that says why.
func advanceTx(ctx context.Context, tx pgx.Tx, actor core.Actor, agentID string, env envRow, mode advanceMode, expected *int64) (bool, error) {
	if err := lockTarget(ctx, tx, agentID, env.id); err != nil {
		return false, err
	}
	cur, exists, err := currentActive(ctx, tx, agentID, env.id)
	if err != nil {
		return false, fmt.Errorf("read active version: %w", err)
	}
	if expected != nil && (!exists || cur.Generation != *expected) {
		return false, core.NewVersionConflict("environment "+env.name, cur.Generation, *expected, "%s is at generation %d, not %d: reload and try again", env.name, cur.Generation, *expected)
	}
	if mode.force {
		switch {
		case !exists || !cur.hasCandidate():
			return false, core.Errorf(core.ErrFailedPrecondition, "%s has no canary to advance", env.name)
		case cur.Strategy.Type != StrategyCanary:
			return false, core.Errorf(core.ErrFailedPrecondition, "a blue/green has no steps: apply the candidate with no strategy to make it the stable version")
		case cur.Paused:
			return false, core.Errorf(core.ErrFailedPrecondition, "the rollout is paused: resume it first")
		}
	} else {
		if !exists || !dueNow(cur, mode.now) {
			return false, nil // someone else advanced it, or it changed, since it was found
		}
		// A step is taken only when the fleets that serve it report it Ready at its split. A Degraded
		// fleet pauses the rollout, and a person decides what happens next; anything else waits.
		phase, msg, err := rolloutHealth(ctx, tx, actor.AccountID, agentID, env, cur)
		if err != nil {
			return false, err
		}
		switch phase {
		case PhaseReady:
		case PhaseDegraded:
			hold := activation{agentID: agentID, env: env, expected: cur.Generation, kind: "canary", candidate: true, strategy: cur.Strategy, paused: true, step: cur.CurrentStep}
			if err := tx.QueryRow(ctx, `SELECT v.id::text, r.id::text, r.digest, v.version, v.status = 'preview' FROM agent_releases r JOIN agent_versions v ON v.id = r.agent_version_id
				WHERE r.id = $1`, cur.CandidateReleaseID).Scan(&hold.version.versionID, &hold.version.releaseID, &hold.version.digest, &hold.version.number, &hold.version.preview); err != nil {
				return false, fmt.Errorf("read the candidate: %w", err)
			}
			if _, err := activate(ctx, tx, actor, hold); err != nil {
				if errors.Is(err, core.ErrConflict) {
					return false, nil
				}
				return false, err
			}
			slog.WarnContext(ctx, "canary paused: a fleet is not healthy", "agent", agentID, "environment", env.name, "step", cur.CurrentStep, "reason", msg)
			return true, nil
		default:
			return false, nil
		}
	}
	var cand versionRow
	err = tx.QueryRow(ctx, `SELECT v.id::text, r.id::text, r.digest, v.version, v.status = 'preview' FROM agent_releases r JOIN agent_versions v ON v.id = r.agent_version_id
		WHERE r.id = $1`, cur.CandidateReleaseID).Scan(&cand.versionID, &cand.releaseID, &cand.digest, &cand.number, &cand.preview)
	if err != nil {
		return false, fmt.Errorf("read the candidate: %w", err)
	}
	a := activation{agentID: agentID, env: env, version: cand, expected: cur.Generation}
	if cur.CurrentStep+1 < len(cur.Strategy.Steps) {
		a.kind, a.candidate, a.strategy, a.paused, a.step = "step", true, cur.Strategy, cur.Paused, cur.CurrentStep+1
	} else {
		a.kind = "complete" // the last step: the candidate becomes the stable version
	}
	if _, err := activate(ctx, tx, actor, a); err != nil {
		if errors.Is(err, core.ErrConflict) && !mode.force {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// AdvanceRollout moves a canary on by one step now, whether or not the step's pause has run, or
// completes it when it is on its last step. It is how a person releases a step that has no pause.
func (s *Service) AdvanceRollout(ctx context.Context, actor core.Actor, in AdvanceInput) (Rollout, error) {
	if !core.IsUUID(in.AgentID) {
		return Rollout{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	var out Rollout
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsDeploy, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, in.Environment)
		if err != nil {
			return err
		}
		if _, err := advanceTx(ctx, tx, actor, in.AgentID, env, advanceMode{now: time.Now(), force: true}, in.ExpectedGeneration); err != nil {
			return err
		}
		out, err = readRollout(ctx, tx, in.AgentID, env)
		return err
	})
	return out, err
}
