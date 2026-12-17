// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// DefaultModelTimeout is the limit of one model call when Config.ModelTimeout is zero.
const DefaultModelTimeout = 60 * time.Second

// DefaultAnswerGrace is how long an answer that arrived may still take to be recorded after shutdown when
// Config.AnswerGrace is zero.
const DefaultAnswerGrace = 5 * time.Second

// modelError names a call that ended at the model timeout. A shutdown (ctx) and a person's stop
// (callCtx) are looked at first: the context of the model call reports them too.
func (e *Engine) modelError(ctx, callCtx, modelCtx context.Context, err error) error {
	if err == nil || ctx.Err() != nil || callCtx.Err() != nil || !errors.Is(modelCtx.Err(), context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("the model did not answer within %s: %w", e.cfg.ModelTimeout, err)
}

// modelRetryPauses is how long the run waits after each failed model call that is asked again.
var modelRetryPauses = [maxModelAttempts - 1]time.Duration{time.Second, 5 * time.Second}

// modelRetry tells process that a failed model call was recorded and has attempts left, so the claim
// is given back for the pause of the attempt. The pause is decided where the failure is recorded, not
// in retryOrFail: a claim that finds the call UNKNOWN retries it at once.
type modelRetry struct{ attempt int }

func (r *modelRetry) Error() string {
	return fmt.Sprintf("engine: model attempt %d failed and is retried after a pause", r.attempt)
}

// recordModelCall records the outcome of a model call. An answer that arrived is paid for and is
// saved even when the engine shuts down: recording has no limit of its own until ctx ends, and
// Config.AnswerGrace after that. A call that failed because of the shutdown is not recorded: the next
// claim finds it DISPATCHING and asks again. A recorded failure that was not refused and has attempts
// left returns a *modelRetry.
func (e *Engine) recordModelCall(ctx context.Context, st *runState, o op, attempt int, result json.RawMessage, callErr error, refused bool) error {
	if callErr != nil {
		if !refused && ctx.Err() != nil {
			return fmt.Errorf("engine: the model call %s was cut off by shutdown: %w: %w", o.Key, ctx.Err(), callErr)
		}
		if err := e.record(ctx, st, o, attempt, result, callErr, refused); err != nil || refused || attempt >= maxModelAttempts {
			return err
		}
		return &modelRetry{attempt: attempt}
	}
	recCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(e.cfg.AnswerGrace, cancel) })
	defer stop()
	err := e.record(recCtx, st, o, attempt, result, nil, false)
	if err != nil && ctx.Err() != nil {
		// Run does not log the errors of a shutdown, and this one loses an answer.
		e.log.Error("engine: an answer that arrived was not saved at shutdown", "run", st.ID, "operation", o.Key, "error", err)
	}
	return err
}
