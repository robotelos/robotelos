// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// recordFn records the outcome of a send: e.record, or e.recordModelCall for a model call, which
// keeps a call that shutdown cut off from being recorded as an answer.
type recordFn func(ctx context.Context, st *runState, o op, attempt int, result json.RawMessage, callErr error, permanent bool) error

// notSent is returned by a send function that found, before it sent anything, that the call is
// refused for good (an agent that is not available to the conversation). sendMarked records it as
// FAILED with e.record and fires no hook.
type notSent struct{ err error }

// ErrNotSent is what a tool provider wraps into its error to say that the call failed before its request was
// sent: the input could not be read, no connection was found, or the connection could not be opened. The
// provider decides by position, never by the kind of the error: an error after the request was sent is not
// ErrNotSent, because the tool may have run. The engine then settles the call FAILED with a fixed text and
// never sends it again; any other error of a call is UNKNOWN.
var ErrNotSent = errors.New("engine: the call was not sent")

// ErrUnreadable is what a provider wraps into its error to say that the call was sent and answered, and that the answer is
// not one the contract of the capability can use (ADR 0058 decision 6). The Operation is recorded UNKNOWN with
// codeResultUnreadable: it is neither looked up nor sent again, and nothing is guessed from the answer.
var ErrUnreadable = errors.New("engine: the answer cannot be read")

// ToolCarried is a Provider of a capability that a pinned tool of a release carries out (ADR 0058). Such a provider decides by
// position whether a call was sent, so the engine believes its ErrNotSent, and the lost answers of its reads are bounded
// (decision 7): after maxReadAttempts the Operation fails, because a read did nothing.
type ToolCarried interface {
	CarriedByTool()
}

func (e *Engine) toolCarried(capability string) bool {
	_, ok := e.cfg.Providers[capability].(ToolCarried)
	return ok
}

func (n *notSent) Error() string { return n.err.Error() }
func (n *notSent) Unwrap() error { return n.err }

// sendMarked sends an Operation that markDispatching moved to DISPATCHING. A person who asks to
// stop must not wait for a slow call: while it is in flight, the run is watched for such a command,
// and the call is ended when one arrives. It ends the operation span with the state the call
// reached, fires Hooks.AfterDispatch (a hook error is returned and nothing is recorded) and
// records the outcome with rec. send returns the result, whether the provider refused the call, and
// the error; a refusal wrapped in ErrRefused counts as refused.
func (e *Engine) sendMarked(ctx context.Context, st *runState, o op, attempt int,
	send func(callCtx context.Context) (json.RawMessage, bool, error), rec recordFn,
) error {
	opCtx, endSpan := e.tel.startOperation(ctx, st.ID, o, attempt)
	callCtx, stopWatching := e.endOnStop(opCtx, st.ID)
	defer stopWatching()
	result, refused, err := send(callCtx)
	if ns, ok := errors.AsType[*notSent](err); ok {
		return e.recordOutcome(ctx, st, o, attempt, nil, ns.err, true, false) // never sent: no refusal by a provider
	}
	// Only a tool call may say that it was not sent: its provider decides by position, before its tools/call.
	// Any other capability that returned ErrNotSent stays on the path below, where an error is UNKNOWN.
	if o.Capability == steps.ToolKindMCP && errors.Is(err, ErrNotSent) {
		endSpan("failed", err)
		return e.settleUnsent(ctx, st, o, steps.StateDispatching, attempt, steps.ReasonNotSent)
	}
	if o.Kind == "capability" && errors.Is(err, ErrNotSent) && e.toolCarried(o.Capability) {
		// A capability carried out by a tool that was never sent: nothing was done, and it is no refusal by a provider.
		endSpan("failed", err)
		return e.recordOutcome(ctx, st, o, attempt, nil, err, true, false)
	}
	refused = refused || (err != nil && errors.Is(err, ErrRefused))
	switch {
	case refused:
		endSpan("failed", err)
	case err != nil:
		endSpan("unknown", err)
	default:
		endSpan("succeeded", nil)
	}
	if h := e.cfg.Hooks.AfterDispatch; h != nil {
		if herr := h(o.Key); herr != nil {
			return herr
		}
	}
	return rec(ctx, st, o, attempt, result, err, refused)
}
