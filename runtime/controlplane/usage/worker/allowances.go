// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

// allowancesPerPass bounds how many allowances one pass applies. Allowances change rarely; the rest waits for the next pass.
const allowancesPerPass = 50

// allowancePass applies the allowances that wait for the meter (robotelos/robotelos#764): a save whose meter call failed, did not
// answer or found another caller's claim, and a re-apply that could not run. It claims one row, applies it with no transaction
// open, records the result, then claims the next. It runs inside the worker's pass and starts no goroutine.
type allowancePass struct {
	store   *usage.AllowanceStore
	applier *usage.AllowanceApplier
	now     func() time.Time
	logger  *slog.Logger
}

// run applies up to allowancesPerPass due allowances and returns how many it recorded as applied. It stops at the first meter
// failure that means the meter is down or slow: the rows after it would fail the same way, and each has its own back-off.
func (p allowancePass) run(ctx context.Context) (int, error) {
	applied := 0
	for range allowancesPerPass {
		// The apply's deadline starts before the statement whose now() starts the claim, so the apply ends before the claim.
		applyCtx, cancel := context.WithTimeout(ctx, p.applier.Deadline())
		c, ok, err := p.store.ClaimDue(ctx, p.applier.ClaimDuration())
		if err != nil || !ok {
			cancel()
			return applied, err
		}
		applyErr := p.applier.Apply(applyCtx, c, p.now().UTC())
		cancel()
		state, rerr := p.record(ctx, c, applyErr)
		if rerr != nil {
			return applied, rerr
		}
		if state == usage.AllowanceApplied {
			applied++
		}
		if applyErr != nil && stopsThePass(applyErr) {
			return applied, fmt.Errorf("apply the allowance of account %s: %w", c.AccountID, applyErr)
		}
	}
	return applied, nil
}

// record writes the result under its own bound, also when the pass was cancelled during the apply.
func (p allowancePass) record(ctx context.Context, c usage.AllowanceClaim, applyErr error) (usage.AllowanceState, error) {
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), usage.AllowanceRecordTimeout)
	defer cancel()
	switch {
	case applyErr == nil:
		return p.store.RecordApplied(recordCtx, c)
	case errors.Is(applyErr, usage.ErrManagedByPlan):
		p.logger.Warn("usage: a plan manages the account's grants; the allowance is marked refused", "account", c.AccountID)
		return p.store.RecordRefused(recordCtx, c, applyErr.Error())
	default:
		p.logger.Error("usage: apply an allowance", "account", c.AccountID, "error", applyErr)
		return p.store.RecordFailed(recordCtx, c, applyErr.Error())
	}
}

// stopsThePass is true for a failure that the next row would meet as well: the meter is down, did not answer in time, or the
// pass was cancelled.
func stopsThePass(err error) bool {
	return errors.Is(err, usage.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}
