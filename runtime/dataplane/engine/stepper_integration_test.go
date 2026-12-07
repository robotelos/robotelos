//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// countingStepModel counts the model steps it is asked.
type countingStepModel struct{ asked atomic.Int32 }

func (m *countingStepModel) Step(context.Context, StepRequest) (StepResult, error) {
	m.asked.Add(1)
	return StepResult{Text: "answer"}, nil
}

// countingPlanner counts the planner calls it is sent.
type countingPlanner struct{ asked atomic.Int32 }

func (m *countingPlanner) Complete(context.Context, ModelRequest) (json.RawMessage, error) {
	m.asked.Add(1)
	return json.RawMessage(`{}`), nil
}

// A model step that another attempt of the same epoch already moved to DISPATCHING is not asked again.
func TestStaleModelStepDispatchAsksNothing(t *testing.T) {
	r := newStaleRig(t)
	sm := &countingStepModel{}
	r.e.cfg.StepModel = sm
	r.seed("model", steps.CapModelStep, "AUTHORIZED", 0)
	st, o := r.loadAsB()
	r.exec(`UPDATE robotelos_engine_operations SET state = 'DISPATCHING', attempt = 1, dispatch_epoch = 2 WHERE run_id = $1`, r.runID)
	if err := r.e.dispatchStep(r.ctx, &st, o, Agent{}); !errors.Is(err, errStale) {
		t.Errorf("the stale model step dispatch returned %v, want errStale", err)
	}
	if n := sm.asked.Load(); n != 0 {
		t.Errorf("the step model was asked %d times by a dispatch that did not take the Operation", n)
	}
	if got := r.str(`SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE run_id = $1`); got != "DISPATCHING/1" {
		t.Errorf("the model step is %s, want DISPATCHING/1", got)
	}
}

// dispatch never sends a model step to the planner: the Operation fails for good, so the run is not
// retried forever.
func TestDispatchNeverSendsAModelStepToThePlanner(t *testing.T) {
	r := newStaleRig(t)
	planner := &countingPlanner{}
	r.e.cfg.Model = planner
	r.seed("model", steps.CapModelStep, "AUTHORIZED", 0)
	st, o := r.loadAsB()
	if err := r.e.dispatch(r.ctx, &st, o); err != nil {
		t.Fatalf("dispatch returned %v, want the Operation recorded", err)
	}
	if n := planner.asked.Load(); n != 0 {
		t.Errorf("the planner was sent %d model steps, want none", n)
	}
	if got := r.str(`SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE run_id = $1`); got != "FAILED/1" {
		t.Errorf("the model step is %s, want FAILED/1", got)
	}
}
