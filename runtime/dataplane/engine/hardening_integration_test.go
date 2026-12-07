//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// funcModel is both the planner and the step model, answering as the test says.
type funcModel func(ctx context.Context) error

func (f funcModel) Complete(ctx context.Context, _ ModelRequest) (json.RawMessage, error) {
	if err := f(ctx); err != nil {
		return nil, err
	}
	return json.RawMessage(`{}`), nil
}

func (f funcModel) Step(ctx context.Context, _ StepRequest) (StepResult, error) {
	if err := f(ctx); err != nil {
		return StepResult{}, err
	}
	return StepResult{Text: "answer"}, nil
}

// modelPaths are the two ways the engine calls a model: the goal path and the react path.
var modelPaths = []struct {
	name, capability string
	send             func(ctx context.Context, e *Engine, m funcModel, st *runState, o op) error
}{
	{"goal", "model.plan", func(ctx context.Context, e *Engine, m funcModel, st *runState, o op) error {
		e.cfg.Model = m
		return e.dispatch(ctx, st, o)
	}},
	{"react", steps.CapModelStep, func(ctx context.Context, e *Engine, m funcModel, st *runState, o op) error {
		e.cfg.StepModel = m
		return e.dispatchStep(ctx, st, o, Agent{})
	}},
}

const opState = `SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE run_id = $1`

// hang never answers: it ends only when its context does.
func hang(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestAHangingModelCallEndsAtTheModelTimeout(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.e.cfg.ModelTimeout = 100 * time.Millisecond
			r.seed("model", p.capability, "AUTHORIZED", 0)
			st, o := r.loadAsB()
			ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second) // bounds a failing test
			defer cancel()
			var retry *modelRetry
			if err := p.send(ctx, r.e, hang, &st, o); !errors.As(err, &retry) || retry.attempt != 1 {
				t.Fatalf("send returned %v, want the failed call recorded and a retry of attempt 1", err)
			}
			if got := r.str(opState); got != "UNKNOWN/1" {
				t.Errorf("the operation is %s, want UNKNOWN/1", got)
			}
			if got := r.str(`SELECT error FROM robotelos_engine_operations WHERE run_id = $1`); !strings.Contains(got, "did not answer within 100ms") {
				t.Errorf("error %q does not say that the call timed out", got)
			}
		})
	}
}

func TestAnAnswerThatArrivedIsSavedAtShutdown(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.seed("model", p.capability, "AUTHORIZED", 0)
			st, o := r.loadAsB()
			ctx, shutdown := context.WithCancel(r.ctx)
			defer shutdown()
			if err := p.send(ctx, r.e, func(context.Context) error { shutdown(); return nil }, &st, o); err != nil {
				t.Fatalf("send returned %v", err)
			}
			if got := r.str(opState); got != "SUCCEEDED/1" {
				t.Errorf("the operation is %s, want SUCCEEDED/1", got)
			}
		})
	}
}

// The shutdown comes while the answer is being recorded: the row is held so that recording waits.
func TestAShutdownDuringRecordingStillSavesTheAnswer(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.seed("model", p.capability, "AUTHORIZED", 0)
			st, o := r.loadAsB()
			ctx, shutdown := context.WithCancel(r.ctx)
			defer shutdown()
			released := make(chan struct{})
			err := p.send(ctx, r.e, func(context.Context) error {
				tx, err := r.admin.BeginTx(r.ctx, nil)
				if err != nil {
					return fmt.Errorf("begin: %w", err)
				}
				if _, err := tx.ExecContext(r.ctx, `SELECT 1 FROM robotelos_engine_operations WHERE run_id = $1 FOR UPDATE`, r.runID); err != nil {
					return errors.Join(err, tx.Rollback())
				}
				go func() {
					defer close(released)
					time.Sleep(200 * time.Millisecond)
					shutdown()
					time.Sleep(200 * time.Millisecond)
					_ = tx.Rollback()
				}()
				return nil
			}, &st, o)
			<-released
			if err != nil {
				t.Fatalf("send returned %v", err)
			}
			if got := r.str(opState); got != "SUCCEEDED/1" {
				t.Errorf("the operation is %s, want SUCCEEDED/1", got)
			}
		})
	}
}

func TestACallCutOffByShutdownIsNotRecorded(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.seed("model", p.capability, "AUTHORIZED", 0)
			st, o := r.loadAsB()
			ctx, shutdown := context.WithCancel(r.ctx)
			defer shutdown()
			cut := errors.New("connection reset")
			err := p.send(ctx, r.e, func(context.Context) error { shutdown(); return cut }, &st, o)
			if !errors.Is(err, context.Canceled) || !errors.Is(err, cut) {
				t.Errorf("send returned %v, want it to wrap the shutdown and the call's error", err)
			}
			if got := r.str(opState); got != "DISPATCHING/1" {
				t.Errorf("the operation is %s, want DISPATCHING/1", got)
			}
		})
	}
}

// A person's stop is looked for at AbandonPoll, not at the claim loop's Poll.
func TestAStopDuringACallIsSeenAtTheAbandonPoll(t *testing.T) {
	r := newStaleRig(t)
	r.e.cfg.Poll, r.e.cfg.AbandonPoll = time.Second, 20*time.Millisecond
	r.exec(`
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason)
		VALUES ('cmd_stop', 'acct_1', 'conv_stale', $1, 'ABANDON', 'stop')`, r.runID)
	start := time.Now()
	ctx, stop := r.e.endOnStop(r.ctx, r.runID)
	defer stop()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the call was not ended")
	}
	if took := time.Since(start); took > 600*time.Millisecond {
		t.Errorf("the stop was seen after %s, want about 20ms", took)
	}
}

// The two tests below are CHARACTERIZATION tests: they pin what the capability path does at shutdown
// today. They use the legacy Invoke path (a Provider that is not an OutcomeProvider); the typed path
// records through the same record() and behaves the same. Unlike the model path (recordModelCall),
// which saves an answer that arrived, the capability path records with the context that ended, so
// nothing is saved. Owner decision: this behaviour stays unchanged; changing it is a separate change.

func capabilityAfterShutdown(t *testing.T, call func(shutdown context.CancelFunc) (json.RawMessage, error)) error {
	t.Helper()
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "AUTHORIZED", 0)
	st, o := r.loadAsB()
	ctx, shutdown := context.WithCancel(r.ctx)
	defer shutdown()
	r.e.cfg.Providers[staleEffect] = funcProvider{invoke: func() (json.RawMessage, error) { return call(shutdown) }}
	err := r.e.dispatch(ctx, &st, o)
	if got := r.str(opState); got != "DISPATCHING/1" {
		t.Errorf("the operation is %s, want DISPATCHING/1 (unrecorded)", got)
	}
	return err
}

// Characterization: an error of a capability that comes with the shutdown is not recorded.
func TestACapabilityErrorAfterShutdownIsNotRecorded(t *testing.T) {
	err := capabilityAfterShutdown(t, func(shutdown context.CancelFunc) (json.RawMessage, error) {
		shutdown()
		return nil, errors.New("connection reset")
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("dispatch returned %v, want it to wrap context.Canceled", err)
	}
}

// Characterization: an answer of a capability that arrives with the shutdown is lost: the effect may
// have happened, and the row stays DISPATCHING (this test pins that; how a later claim settles it is
// not checked here).
func TestACapabilityAnswerAfterShutdownIsLost(t *testing.T) {
	err := capabilityAfterShutdown(t, func(shutdown context.CancelFunc) (json.RawMessage, error) {
		shutdown()
		return json.RawMessage(`{"ok":true}`), nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("dispatch returned %v, want it to wrap context.Canceled", err)
	}
}

// A limit of the account or the member is final: asking the model again is refused again, so the call is failed at once and not retried.
func TestAModelCallRefusedByALimitIsFailedAtOnceAndNotRetried(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.seed("model", p.capability, "AUTHORIZED", 0)
			st, o := r.loadAsB()
			ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
			defer cancel()
			limit := funcModel(func(context.Context) error { return &usage.LimitError{Reason: usage.ReasonSuspended} })
			var retry *modelRetry
			if err := p.send(ctx, r.e, limit, &st, o); errors.As(err, &retry) {
				t.Fatalf("send returned %v: a limit must not be retried", err)
			}
			if got := r.str(opState); got != "FAILED/1" {
				t.Errorf("the operation is %s, want FAILED/1", got)
			}
		})
	}
}
