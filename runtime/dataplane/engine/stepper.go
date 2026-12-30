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
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// stepRun takes a ReAct run one step further (ADR 0024): react.Next decides from the committed
// Operations, and the engine carries the decision out. It reports no further progress only after
// a dispatch was recorded, so process gives the claim back after every call; a commit that bumps
// no fact sequence goes on in this pass, because the release would leave the run without a wake.
func (e *Engine) stepRun(ctx context.Context, st *runState) (bool, error) {
	view := reactView(st)
	// A run whose answer was posted is done whatever its agent is now: the release reaches only
	// tool calls, so the decision needs none, and a refusal that arrives now changes nothing.
	if _, done := react.Next(view, react.Spec{}).(steps.Done); done {
		return true, e.complete(ctx, st)
	}
	// An answer already decided is settled before the agent is asked for: admission decides only
	// the next step, so a refusal after a crash in the middle of sending neither posts twice nor
	// pauses a run whose answer went out. Sending gives the claim back (D3); settling by evidence
	// goes on in this pass. An unfinished model step still waits for admission.
	for _, o := range orderedOps(st) {
		if o.Capability == steps.CapModelStep || (o.Capability == steps.ToolKindMCP && o.State == steps.StateAuthorized) {
			continue // a model step or a tool call is sent only after the agent is admitted
		}
		switch o.State {
		case steps.StateAuthorized:
			return false, e.dispatch(ctx, st, o)
		case steps.StateDispatching, steps.StateUnknown:
			return true, e.advanceOp(ctx, st, o)
		}
	}
	if e.cfg.Agents == nil || e.cfg.StepModel == nil {
		return e.stopReact(ctx, st, "strategy_not_allowed", "strategy_not_allowed", stopNotAllowed)
	}
	agent, err := e.admitForRun(ctx, st)
	switch {
	case errors.Is(err, ErrRefused):
		// The agent is not available to this conversation: an answer, so the run stops once. Any
		// other error may pass and is retried, unlike the goal path, which fails the Operation.
		return e.stopReact(ctx, st, "not_authorized", "agent_refused", stopNotAllowed)
	case err != nil:
		return false, fmt.Errorf("engine: admit the agent of %s: %w", st.ID, err)
	}
	if agent.Strategy != steps.StrategyReact || agent.React == nil {
		return e.stopReact(ctx, st, "strategy_not_allowed", "strategy_not_allowed", stopNotAllowed)
	}
	// The revision comes from the pin, never from the release text: the spec is copied so a shared one is not changed.
	spec := *agent.React
	spec.EffectiveRevision = agent.EffectiveRevision
	switch req := react.Next(view, spec).(type) {
	case steps.Advance:
		o := st.Ops[req.Key]
		if o.State != steps.StateAuthorized {
			return true, e.advanceOp(ctx, st, o) // a model step is asked again, a capability resolved by evidence
		}
		if o.Capability == steps.CapModelStep {
			return false, e.dispatchStep(ctx, st, o, agent)
		}
		if o.Capability == steps.ToolKindMCP {
			return e.sendTool(ctx, st, o)
		}
		return false, e.dispatch(ctx, st, o)
	case steps.Model:
		in, err := json.Marshal(stepInput{Step: req.Step, Final: req.Final, ReleaseDigest: spec.ReleaseDigest, After: settledBefore(st)})
		if err != nil {
			return false, fmt.Errorf("engine: encode the model step: %w", err)
		}
		return true, e.createReactOp(ctx, st, op{Key: req.Key, Kind: "model", Capability: steps.CapModelStep, Input: in}, "model_step")
	case steps.Emit:
		sum := sha256.Sum256([]byte(st.ID + "/" + req.Key))
		in, err := json.Marshal(map[string]string{
			"conversation_id": st.Conversation, "agent_id": st.Request.AgentID,
			"event_id": "evt_" + hex.EncodeToString(sum[:12]), "text": req.Text,
		})
		if err != nil {
			return false, fmt.Errorf("engine: encode the answer: %w", err)
		}
		return true, e.createReactOp(ctx, st, op{Key: req.Key, Kind: "capability", Capability: steps.CapSay, Input: in}, "answer")
	case steps.Stop:
		return e.stopReact(ctx, st, req.Why, req.Why, req.Code)
	case steps.Invoke:
		return e.invokeTool(ctx, st, req, spec)
	default:
		return e.stopReact(ctx, st, "tool_not_supported", "tool_not_supported", stopInternal)
	}
}

// DefaultAdmitTimeout bounds the admission of the agent of a ReAct step. Admission reads only the data database, and
// only for a conversation or a release this node has not seen; a slower answer is an outage, not a wait that holds
// the claim. The goal path is not bounded here.
const DefaultAdmitTimeout = 5 * time.Second

// admitTimeout is the bound in use; a test shortens it.
var admitTimeout = DefaultAdmitTimeout

// admitForRun asks for the agent of a ReAct run within admitTimeout. A timeout is the context's error: it is retried,
// it is never ErrRefused, and nothing downstream stores it.
func (e *Engine) admitForRun(ctx context.Context, st *runState) (Agent, error) {
	ctx, cancel := context.WithTimeout(ctx, admitTimeout)
	defer cancel()
	return e.cfg.Agents.Admit(ctx, st.Account, st.Request.AgentID, st.Conversation, st.Request.Origin)
}

// sendTool is the only place a ReAct tool call is sent. Right before the mark it checks the stored Operation
// again, so a call that was decided before a restart is checked as if it were new: the stored send flags, then the
// release it was decided under, read uncached. A call either check refuses is settled FAILED with a fixed text and
// the run goes on. The release checker gets releaseCheckTries bounded tries; when none answers, the call is settled
// release_check_unavailable and the step reports no further progress, so the claim is given back before the next model
// step. A cancelled context (shutdown) settles nothing.
func (e *Engine) sendTool(ctx context.Context, st *runState, o op) (bool, error) {
	in, err := steps.DecodeToolInput(o.Input)
	if err != nil {
		// The provider could not read it either: nothing can be checked, so nothing is sent.
		return true, e.settleUnsent(ctx, st, o, steps.StateAuthorized, o.Attempt, steps.ReasonNotSent)
	}
	if reason := in.MaySend(); reason != "" {
		return true, e.settleUnsent(ctx, st, o, steps.StateAuthorized, o.Attempt, reason)
	}
	if e.cfg.Releases == nil {
		return true, e.settleUnsent(ctx, st, o, steps.StateAuthorized, o.Attempt, steps.ReasonReleaseInactive)
	}
	active, err := e.releaseActive(ctx, st.Account, in.AgentID, in.ReleaseDigest)
	switch {
	case ctx.Err() != nil:
		return false, fmt.Errorf("engine: ask whether the release of %s is active: %w", st.ID, ctx.Err())
	case err != nil:
		e.log.Warn("the release checker did not answer; the tool call is not sent", "run", st.ID, "error", err)
		return false, e.settleUnsent(ctx, st, o, steps.StateAuthorized, o.Attempt, steps.ReasonReleaseCheckUnavailable)
	}
	if !active {
		return true, e.settleUnsent(ctx, st, o, steps.StateAuthorized, o.Attempt, steps.ReasonReleaseInactive)
	}
	return false, e.dispatch(ctx, st, o)
}

// stepInput is the frozen input of a model step: what it follows, by digest.
type stepInput struct {
	Step          int       `json:"step"`
	Final         bool      `json:"final"`
	ReleaseDigest string    `json:"release_digest"`
	After         []settled `json:"after"`
}

type settled struct {
	OpKey        string `json:"op_key"`
	ResultDigest string `json:"result_digest"`
}

// settledBefore lists the model steps and tool calls that succeeded, by their stored digest.
func settledBefore(st *runState) []settled {
	out := []settled{}
	for _, o := range orderedOps(st) {
		if (o.State == steps.StateSucceeded && strings.HasPrefix(o.Key, "m")) || neverSent(o) {
			out = append(out, settled{OpKey: o.Key, ResultDigest: o.ResultDigest})
		}
	}
	return out
}

// complete finishes a run whose answer was posted.
func (e *Engine) complete(ctx context.Context, st *runState) error {
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'COMPLETED', wake_at = NULL WHERE run_id = $1`, st.ID); err != nil {
			return fmt.Errorf("engine: complete run %s: %w", st.ID, err)
		}
		return nil
	})
	if err == nil {
		e.runEnded(ctx, st, "completed")
		if forcedFinalAnswered(st) {
			e.tel.reactStop(ctx, stopFinalForced)
		}
		e.logReact(ctx, st.ID, "", "completed", "")
	}
	return err
}

// reactView is the ledger react.Next decides from. A model step carries the final flag frozen in
// its stored input; an input that cannot be read leaves the flag false.
func reactView(st *runState) steps.Ledger {
	view := steps.Ledger{}
	for _, o := range orderedOps(st) {
		v := steps.Op{Key: o.Key, Capability: o.Capability, State: o.State, Attempt: o.Attempt, Result: o.Result}
		if o.Capability == steps.CapModelStep {
			var in stepInput
			if json.Unmarshal(o.Input, &in) == nil {
				v.Final = in.Final
			}
		}
		view.Ops = append(view.Ops, v)
	}
	return view
}

// The tries of the release checker within one step. Together they take at most releaseCheckTries*releaseCheckTry plus
// the waits, 7.5s: with the 5s admission (DefaultAdmitTimeout), the 60s limit of a tool call and its 1s close they come
// to 5 + 7.5 + 60 + 1 = 73.5s, inside the 75s lease floor (a test pins the sum).
const releaseCheckTries = 3

var (
	releaseCheckTry   = 1500 * time.Millisecond
	releaseCheckWaits = [releaseCheckTries - 1]time.Duration{time.Second, 2 * time.Second}
)

// releaseActive asks the release checker up to releaseCheckTries times, each try bounded by releaseCheckTry. It returns
// the first answer, or the last error. A cancelled ctx ends it at once with ctx's error.
func (e *Engine) releaseActive(ctx context.Context, accountID, agentID, releaseDigest string) (bool, error) {
	var err error
	for try := range releaseCheckTries {
		if try > 0 {
			t := time.NewTimer(releaseCheckWaits[try-1])
			select {
			case <-ctx.Done():
				t.Stop()
				return false, ctx.Err()
			case <-t.C:
			}
		}
		tctx, cancel := context.WithTimeout(ctx, releaseCheckTry)
		var active bool
		active, err = e.cfg.Releases.ReleaseActive(tctx, accountID, agentID, e.cfg.Environment, releaseDigest)
		cancel()
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err == nil {
			return active, nil
		}
	}
	return false, fmt.Errorf("engine: the release checker failed %d times: %w", releaseCheckTries, err)
}
