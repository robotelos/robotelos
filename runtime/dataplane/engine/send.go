// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
)

// recordFn records the outcome of a send: e.record, or e.recordModelCall for a model call, which
// keeps a call that shutdown cut off from being recorded as an answer.
type recordFn func(ctx context.Context, st *runState, o op, attempt int, result json.RawMessage, callErr error, permanent bool) error

// notSent is returned by a send function that found, before it sent anything, that the call is
// refused for good (an agent that is not available to the conversation). sendMarked records it as
// FAILED with e.record and fires no hook.
type notSent struct{ err error }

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
