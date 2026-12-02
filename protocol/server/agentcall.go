// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// defaultTurnTimeout limits one agent call when neither the server nor the agent's spec
// sets a limit. Long enough for a model call with a few tool rounds.
const defaultTurnTimeout = 5 * time.Minute

// errTurnTimeout is the cause of an agent call's context when its time limit passes.
var errTurnTimeout = errors.New("the agent ran past its time limit")

// Fault reasons, the values of the reason attribute of robotelos.turn.faults.
const (
	faultPanic       = "panic"
	faultTimeout     = "timeout"
	faultUnavailable = "unavailable"
	faultServerPanic = "server_panic"
)

// timeoutFor is the time limit of one call into the agent, or zero for none.
func (s *Server) timeoutFor(spec AgentSpec) time.Duration {
	d := spec.TurnTimeout
	if d == 0 {
		d = s.turnTimeout
	}
	return max(d, 0)
}

// callAgent runs one call into an agent's code with two guards, after Watermill's
// Recoverer and Timeout middleware. A panic becomes an error, so the turn ends as a
// failed outcome and the process keeps running. The call gets a context that ends at the
// agent's time limit; an agent that returns an error after the limit has passed reports a
// timeout, and the turn ends as a failed outcome as well.
//
// Each call gets its own limit from the context it is given, so a second call in the same
// turn never inherits a deadline that has already passed. The context given must not be
// done already; the caller checks that.
//
// The guard cannot stop an agent that ignores its context: Agent requires honoring it.
func (s *Server) callAgent(ctx context.Context, spec AgentSpec, t *store.Turn, call func(context.Context) (protocol.AgentTurn, error)) (turn protocol.AgentTurn, err error) {
	if d := s.timeoutFor(spec); d > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, d, errTurnTimeout)
		defer cancel()
	}
	defer func() {
		if r := recover(); r != nil {
			s.fault(ctx, spec.ID, faultPanic)
			s.log.Error("agent panicked; the turn ends as failed", "agent", spec.ID, "conversation", t.ConversationID,
				"turn", t.ID, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			turn, err = protocol.AgentTurn{}, fmt.Errorf("agent %s panicked: %v", spec.ID, r)
		}
	}()
	turn, err = call(ctx)
	if err != nil && errors.Is(context.Cause(ctx), errTurnTimeout) {
		s.fault(ctx, spec.ID, faultTimeout)
		return protocol.AgentTurn{}, fmt.Errorf("agent %s: %w after %s: %w", spec.ID, errTurnTimeout, s.timeoutFor(spec), err)
	}
	return turn, err
}

// runTurnGuarded runs a turn and keeps a panic in the server's own code from ending the
// process. The turn is left as it is: its lease expires, another worker claims it as a new
// attempt, and the attempt limit ends it as failed if the panic repeats.
func (s *Server) runTurnGuarded(owner string, t *store.Turn) (released bool) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		s.fault(context.Background(), t.AgentID, faultServerPanic)
		s.log.Error("panic while running a turn; it is retried after its lease", "agent", t.AgentID,
			"conversation", t.ConversationID, "turn", t.ID, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
	}()
	return s.runTurn(owner, t)
}

func (s *Server) fault(ctx context.Context, agentID, reason string) {
	s.metrics.Count(context.WithoutCancel(ctx), s.metrics.TurnFaults, 1,
		attr(telemetry.KeyAgentID, agentID), attr(telemetry.KeyReason, reason))
}
