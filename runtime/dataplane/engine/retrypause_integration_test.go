//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// reactAdmitter admits every conversation to one react release without tools.
type reactAdmitter struct{}

func (reactAdmitter) Admit(context.Context, string, string, string, Origin) (Agent, error) {
	spec := &react.Spec{AgentID: "concierge", ReleaseDigest: "sha256:rel", MaxSteps: 10}
	return Agent{Digest: spec.ReleaseDigest, Strategy: steps.StrategyReact, React: spec}, nil
}

// goalAdmitter admits every conversation to one release of the goal path, which refuses a react release (admitForPlanner).
type goalAdmitter struct{}

func (goalAdmitter) Admit(context.Context, string, string, string, Origin) (Agent, error) {
	return Agent{Digest: "sha256:rel"}, nil
}

// pauseRig is a run whose model calls fail with fail, driven one claim at a time by RunOnce.
type pauseRig struct {
	*staleRig
	asked atomic.Int32
}

func newPauseRig(t *testing.T, strategy string, fail error) *pauseRig {
	t.Helper()
	r := &pauseRig{staleRig: newStaleRig(t)}
	m := funcModel(func(context.Context) error {
		r.asked.Add(1)
		return fail
	})
	r.e.cfg.Model, r.e.cfg.StepModel, r.e.cfg.Agents = m, m, goalAdmitter{}
	if strategy == steps.StrategyReact {
		r.e.cfg.Agents = reactAdmitter{}
		r.exec(`UPDATE robotelos_engine_runs SET request = jsonb_set(request::jsonb, '{strategy}', to_jsonb($2::text))::json WHERE run_id = $1`, r.runID, strategy)
	}
	return r
}

func (r *pauseRig) runOnce(e *Engine) bool {
	r.t.Helper()
	worked, err := e.RunOnce(r.ctx)
	if err != nil {
		r.t.Fatalf("the pass failed: %v", err)
	}
	return worked
}

// modelOp is state/attempt of the model Operation.
func (r *pauseRig) modelOp() string {
	r.t.Helper()
	return r.str(`SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE run_id = $1 AND kind = 'model'`)
}

// requirePause asserts that the claim was given back and the run wakes in about want seconds.
func (r *pauseRig) requirePause(want float64) {
	r.t.Helper()
	left, err := strconv.ParseFloat(r.str(`SELECT coalesce(extract(epoch FROM wake_at - now()), -1)::text FROM robotelos_engine_runs WHERE run_id = $1`), 64)
	if err != nil {
		r.t.Fatal(err)
	}
	if left > want || left < want-0.7 {
		r.t.Errorf("the run wakes in %.3fs, want about %.0fs", left, want)
	}
	if got := r.str(`SELECT owner || '/' || (lease_until IS NULL)::text FROM robotelos_engine_runs WHERE run_id = $1`); got != "/true" {
		r.t.Errorf("owner/lease free = %q, want the claim given back", got)
	}
}

func (r *pauseRig) wakeNow() {
	r.t.Helper()
	r.exec(`UPDATE robotelos_engine_runs SET wake_at = now() - interval '1 second' WHERE run_id = $1`, r.runID)
}

var strategies = []struct{ name, strategy string }{{"goal", ""}, {"react", steps.StrategyReact}}

func TestAFailedModelCallPausesOneThenFiveSecondsAndStopsAfterTheThird(t *testing.T) {
	for _, s := range strategies {
		t.Run(s.name, func(t *testing.T) {
			r := newPauseRig(t, s.strategy, errors.New("unavailable"))
			for attempt, pause := range []float64{1, 5} {
				if !r.runOnce(r.e) {
					t.Fatalf("attempt %d: nothing was claimed", attempt+1)
				}
				if got, want := r.modelOp(), fmt.Sprintf("UNKNOWN/%d", attempt+1); got != want {
					t.Fatalf("the model call is %s, want %s", got, want)
				}
				r.requirePause(pause)
				// A restarted engine does not retry before the stored time.
				cfg := r.e.cfg
				cfg.Owner = "engine-restarted"
				restarted, err := New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if r.runOnce(restarted) {
					t.Fatalf("attempt %d: the run was claimed during its pause", attempt+1)
				}
				r.wakeNow()
			}
			r.runOnce(r.e)
			// No pause after the last attempt: the goal path gives up in the same pass; react gives its claim
			// back after every call, so the run is claimable at once and the next claim gives up.
			if s.strategy == steps.StrategyReact && !r.runOnce(r.e) {
				t.Fatal("the run pauses after its last attempt")
			}
			if got := r.modelOp(); got != "FAILED/3" {
				t.Errorf("after the third failure the model call is %s, want FAILED/3", got)
			}
			if n := r.asked.Load(); n != 3 {
				t.Errorf("the model was asked %d times, want 3", n)
			}
		})
	}
}

func TestAbandonDuringARetryPauseActsAtOnce(t *testing.T) {
	for _, s := range strategies {
		t.Run(s.name, func(t *testing.T) {
			r := newPauseRig(t, s.strategy, errors.New("unavailable"))
			r.runOnce(r.e)
			r.runOnce(r.e) // nothing: the run pauses
			r.exec(`
				INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason)
				VALUES ('cmd_stop', 'acct_1', 'conv_stale', $1, 'ABANDON', 'stop')`, r.runID)
			if !r.runOnce(r.e) {
				t.Fatal("the run was not claimed for the stop")
			}
			if got := r.modelOp(); got != "CANCELLED/1" {
				t.Errorf("the model call is %s, want CANCELLED/1", got)
			}
			if n := r.asked.Load(); n != 1 {
				t.Errorf("the model was asked %d times, want once", n)
			}
		})
	}
}

func TestARefusedModelCallDoesNotPause(t *testing.T) {
	for _, s := range strategies {
		t.Run(s.name, func(t *testing.T) {
			r := newPauseRig(t, s.strategy, fmt.Errorf("content policy: %w", ErrRefused))
			r.runOnce(r.e)
			if got := r.modelOp(); got != "FAILED/1" {
				t.Errorf("the model call is %s, want FAILED/1", got)
			}
			if got := r.str(`SELECT coalesce(wake_at > now(), false)::text FROM robotelos_engine_runs WHERE run_id = $1`); got != "false" {
				t.Error("the run pauses after a refusal")
			}
			if n := r.asked.Load(); n != 1 {
				t.Errorf("the model was asked %d times, want once", n)
			}
		})
	}
}

// newReplanRig is a run with an adopted plan, a pending wish to change it, and a planner that fails.
func newReplanRig(t *testing.T) *pauseRig {
	t.Helper()
	r := newPauseRig(t, "", errors.New("unavailable"))
	r.adoptPlan()
	r.command("cmd_replan", "REPLAN", "")
	return r
}

func (r *pauseRig) adoptPlan() {
	r.t.Helper()
	proposal := taskplanner.Proposal{Steps: []taskplanner.ProposedStep{
		{Key: "look", Capability: staleQuery, Input: json.RawMessage(`{}`), Produces: map[string]string{"found": "ok"}},
	}}
	proposal.Goal.Statement = "order it"
	proposal.Goal.SuccessCriteria = []goals.Criterion{{Key: "done", Fact: "found", Op: goals.OpExists}}
	plan, err := taskplanner.Compile(proposal, map[string]string{staleQuery: "1"})
	if err != nil {
		r.t.Fatal(err)
	}
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.e.adopt(r.ctx, &st, plan); err != nil {
		r.t.Fatal(err)
	}
}

// command records a pending command as the application does: wake_at is not touched.
func (r *pauseRig) command(id, kind, subject string) {
	r.t.Helper()
	r.exec(`
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject, reason)
		VALUES ($2, 'acct_1', 'conv_stale', $1, $3, $4, 'because')`, r.runID, id, kind, subject)
}

func (r *pauseRig) commandStatus(id string) string {
	r.t.Helper()
	return r.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE run_id = $1 AND command_id = '` + id + `'`)
}

// failReplanThrice drives the planner calls of a replan to their end, one claim after each pause.
func (r *pauseRig) failReplanThrice(duringPause func(attempt int)) {
	r.t.Helper()
	for attempt, pause := range []float64{1, 5} {
		if !r.runOnce(r.e) {
			r.t.Fatalf("attempt %d: nothing was claimed", attempt+1)
		}
		if got, want := r.modelOp(), fmt.Sprintf("UNKNOWN/%d", attempt+1); got != want {
			r.t.Fatalf("the planner call is %s, want %s", got, want)
		}
		r.requirePause(pause)
		if duringPause != nil {
			duringPause(attempt + 1)
		}
		if r.runOnce(r.e) {
			r.t.Fatalf("attempt %d: the run was claimed during its pause", attempt+1)
		}
		r.wakeNow()
	}
	// The report of the refusal has no provider in this rig: the error of that pass is not looked at.
	if worked, err := r.e.RunOnce(r.ctx); !worked {
		r.t.Fatalf("the third attempt was not claimed: %v", err)
	}
	if got := r.modelOp(); got != "FAILED/3" {
		r.t.Errorf("after the third failure the planner call is %s, want FAILED/3", got)
	}
	if n := r.asked.Load(); n != 3 {
		r.t.Errorf("the planner was asked %d times, want 3", n)
	}
	if got := r.commandStatus("cmd_replan"); got != "REJECTED/PLANNER_FAILED" {
		r.t.Errorf("the replan is %s, want REJECTED/PLANNER_FAILED", got)
	}
}

func TestAFailingReplanPausesOneThenFiveSecondsAndIsRefused(t *testing.T) {
	newReplanRig(t).failReplanThrice(nil)
}

func TestACommandDuringAReplanPauseWaitsAndIsAppliedAfterwards(t *testing.T) {
	r := newReplanRig(t)
	r.failReplanThrice(func(attempt int) {
		if attempt == 1 {
			r.command("cmd_yes", "APPROVE", "wait_gone")
		}
		if got := r.commandStatus("cmd_yes"); got != "PENDING/" {
			t.Errorf("during the pause the approval is %s, want PENDING", got)
		}
	})
	for range 3 {
		if r.commandStatus("cmd_yes") != "PENDING/" {
			return
		}
		r.wakeNow()
		_, _ = r.e.RunOnce(r.ctx)
	}
	if got := r.commandStatus("cmd_yes"); got == "PENDING/" {
		t.Error("the approval was not applied after the replan")
	}
}

func TestAbandonDuringAReplanPauseActsAtOnce(t *testing.T) {
	r := newReplanRig(t)
	r.runOnce(r.e)
	r.requirePause(1)
	r.command("cmd_stop", "ABANDON", "")
	if worked, err := r.e.RunOnce(r.ctx); !worked {
		t.Fatalf("the run was not claimed for the stop: %v", err)
	}
	if got := r.modelOp(); got != "CANCELLED/1" {
		t.Errorf("the planner call is %s, want CANCELLED/1", got)
	}
	if n := r.asked.Load(); n != 1 {
		t.Errorf("the planner was asked %d times, want once", n)
	}
}

func TestACommandOnARunWithoutAFailedModelCallIsClaimedAtOnce(t *testing.T) {
	r := newPauseRig(t, "", errors.New("unavailable"))
	r.adoptPlan()
	r.exec(`UPDATE robotelos_engine_runs SET wake_at = now() + interval '1 hour' WHERE run_id = $1`, r.runID)
	if r.runOnce(r.e) {
		t.Fatal("the run was claimed before its time")
	}
	r.command("cmd_yes", "APPROVE", "wait_gone")
	if worked, err := r.e.RunOnce(r.ctx); !worked {
		t.Fatalf("the run was not claimed for the command: %v", err)
	}
}

// A run that cannot be read is given back and woken later, not held until the lease ends.
func TestALoadFailureReleasesTheClaimAndSetsAWake(t *testing.T) {
	r := newPauseRig(t, "", nil)
	r.exec(`UPDATE robotelos_engine_runs SET request = '"not a request"' WHERE run_id = $1`, r.runID)
	worked, err := r.e.RunOnce(r.ctx)
	if !worked || err == nil {
		t.Fatalf("RunOnce returned %v, %v, want the claimed run and the load failure", worked, err)
	}
	r.requirePause(1)
}

// errAdmitter fails every admission with err.
type errAdmitter struct{ err error }

func (a errAdmitter) Admit(context.Context, string, string, string, Origin) (Agent, error) {
	return Agent{}, a.err
}

func TestAReactRunStopsOnARefusalOfTheAdmissionAndRetriesAnyOtherError(t *testing.T) {
	ops := func(r *pauseRig) string {
		return r.str(`SELECT count(*) FILTER (WHERE capability = 'conversation.post')::text || '/' || count(*) FILTER (WHERE kind = 'model')::text FROM robotelos_engine_operations WHERE run_id = $1`)
	}
	refused := newPauseRig(t, steps.StrategyReact, nil)
	refused.e.cfg.Agents = errAdmitter{fmt.Errorf("the agent cannot run: %w", ErrRefused)}
	refused.runOnce(refused.e)
	if got := ops(refused); got != "1/0" {
		t.Errorf("after a refusal the run has %s report/model operations, want 1/0: it stops once without asking the model", got)
	}
	transient := newPauseRig(t, steps.StrategyReact, nil)
	transient.e.cfg.Agents = errAdmitter{errors.New("the data database is down")}
	// The pass reports the error and gives the claim back, so that the next pass tries again.
	if _, err := transient.e.RunOnce(transient.ctx); err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("RunOnce = %v, want the transient error, which is not a refusal", err)
	}
	if got := ops(transient); got != "0/0" {
		t.Errorf("after a transient error the run has %s report/model operations, want 0/0: nothing is decided", got)
	}
	if n := refused.asked.Load() + transient.asked.Load(); n != 0 {
		t.Errorf("the model was asked %d times, want never", n)
	}
}
