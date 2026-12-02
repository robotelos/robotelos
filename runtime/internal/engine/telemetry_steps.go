// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/steps"
)

// newReactSteps creates robotelos.react.steps. A failed registration leaves an instrument that records
// nothing, as for the other instruments of the engine.
func newReactSteps(m metric.Meter) metric.Int64Histogram {
	h, _ := m.Int64Histogram("robotelos.react.steps",
		metric.WithDescription("Model steps of a ReAct run when it ends, by outcome (completed, paused, cancelled)"),
		metric.WithUnit("{step}"),
		metric.WithExplicitBucketBoundaries(0, 1, 2, 3, 4, 5, 6, 8, 10, 15, 20, 30, 50))
	return h
}

// newReactToolCalls creates robotelos.react.tool.calls.
func newReactToolCalls(m metric.Meter) metric.Int64Counter {
	c, _ := m.Int64Counter("robotelos.react.tool.calls",
		metric.WithDescription("Tool calls of ReAct runs by kind and outcome (ok, error_result, unknown, refused); a call that is unknown and later succeeds counts twice, a cancelled call is not counted"),
		metric.WithUnit("{call}"))
	return c
}

// toolCall counts the outcome a tool call of a ReAct run reached. The outcomes are the closed set of
// the plan: SUCCEEDED is ok, or error_result when the tool answered with an error; UNKNOWN is
// unknown; FAILED is refused. Most failed calls were never sent, but not all: a call that is UNKNOWN or
// DISPATCHING and has no provider left to ask is set to FAILED, and counts refused after unknown. Any other
// state, and any other capability, counts nothing. Never a tool name, an argument or a result text.
func (t *telemetry) toolCall(ctx context.Context, capability string, state steps.OpState, result json.RawMessage) {
	if capability != steps.ToolKindMCP {
		return
	}
	var outcome string
	switch state {
	case steps.StateSucceeded:
		outcome = "ok"
		var out steps.ToolOutput
		if json.Unmarshal(result, &out) == nil && out.IsError {
			outcome = "error_result"
		}
	case steps.StateUnknown:
		outcome = "unknown"
	case steps.StateFailed:
		outcome = "refused"
	default:
		return
	}
	t.toolCalls.Add(ctx, 1, attrs(obs.KeyToolKind.String(steps.ToolKindMCP), obs.KeyOutcome.String(outcome)))
}

// runEnded records the end of a run, after the commit that ended it. For a ReAct run it also records
// the model.step Operations the run has created, in whatever state they are. A paused run that goes
// on records again at its next end, with the cumulative number.
func (e *Engine) runEnded(ctx context.Context, st *runState, outcome string) {
	e.tel.runEnded(ctx, outcome, st.CreatedAt)
	if st.Request.Strategy != steps.StrategyReact {
		return
	}
	var n int64
	for _, o := range st.Ops {
		if o.Capability == steps.CapModelStep {
			n++
		}
	}
	e.tel.reactSteps.Record(ctx, n, attrs(obs.KeyOutcome.String(outcome)))
}

// logReact records one decision of a ReAct run, after it was committed. Every value is a key or a
// word from a closed set: never what a person or a model said.
func (e *Engine) logReact(ctx context.Context, runID, opKey, outcome, reason string) {
	e.log.LogAttrs(ctx, slog.LevelInfo, "react decision",
		slog.String("run", runID), slog.String("op", opKey), slog.String("outcome", outcome), slog.String("reason", reason))
}

// createReactOp commits the intent of a ReAct Operation and records the decision.
func (e *Engine) createReactOp(ctx context.Context, st *runState, o op, decision string) error {
	if err := e.createOp(ctx, st, o); err != nil {
		return err
	}
	e.logReact(ctx, st.ID, o.Key, decision, "")
	return nil
}

// stopReact is stop for a ReAct run, with one record per decision to stop. A stop takes several
// passes: the decision is recorded when its report is committed. A run that goes on and stops again
// for the same reason makes no new report: it is recorded when it is paused or cancelled, told apart
// by a report that an earlier claim sent. A crash or a retry between sending the report and the
// pause therefore records the stop a second time.
func (e *Engine) stopReact(ctx context.Context, st *runState, code, reason, why string) (bool, error) {
	key := stopReportRoot + strings.ToLower(why)
	rep, made := st.Ops[key]
	again := made && rep.DispatchEpoch != st.Epoch &&
		rep.State != steps.StateAuthorized && rep.State != steps.StateDispatching && rep.State != steps.StateUnknown
	progressed, err := e.stop(ctx, st, code, reason, why)
	if err == nil && (!made || again) {
		e.logReact(ctx, st.ID, key, "stop", code)
	}
	return progressed, err
}

// stopRun is the stop of a path that both strategies reach: a ReAct run records the decision too.
func (e *Engine) stopRun(ctx context.Context, st *runState, code, reason, why string) (bool, error) {
	if st.Request.Strategy == steps.StrategyReact {
		return e.stopReact(ctx, st, code, reason, why)
	}
	return e.stop(ctx, st, code, reason, why)
}
