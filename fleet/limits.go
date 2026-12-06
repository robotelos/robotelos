// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// LimitsControl is the control plane as the limits loop sees it.
type LimitsControl interface {
	GetUsageLimits(ctx context.Context) (UsageLimits, error)
}

// LimitsSink is where the state goes: the data database, which the data plane reads (ADR 0038, hard stop).
type LimitsSink interface {
	// ReplaceUsageLimits stores the state whole, so a limit that was lifted leaves with the rest.
	ReplaceUsageLimits(ctx context.Context, l UsageLimits) error
}

// LimitsLoop copies the limit state of the control plane to the data database until its context ends. A control plane that is
// down leaves the last state in place; the data plane distrusts it when it grows too old and then lets calls through.
type LimitsLoop struct {
	Control LimitsControl
	Sink    LimitsSink
	// Interval is the wait between copies; zero selects 15 seconds.
	Interval time.Duration
	Log      *slog.Logger
}

func (l *LimitsLoop) init() error {
	if l.Control == nil || l.Sink == nil {
		return errors.New("a limits loop needs a control plane and a sink")
	}
	if l.Interval <= 0 {
		l.Interval = 15 * time.Second
	}
	if l.Log == nil {
		l.Log = slog.Default()
	}
	return nil
}

// Once copies the state once. It writes nothing while the control plane has computed none.
func (l *LimitsLoop) Once(ctx context.Context) error {
	if err := l.init(); err != nil {
		return err
	}
	state, err := l.Control.GetUsageLimits(ctx)
	if err != nil {
		return fmt.Errorf("read the usage limits: %w", err)
	}
	if state.ComputedAt.IsZero() {
		return nil
	}
	if err := l.Sink.ReplaceUsageLimits(ctx, state); err != nil {
		return fmt.Errorf("store the usage limits: %w", err)
	}
	return nil
}

// Run copies until ctx ends and returns the error of the context.
func (l *LimitsLoop) Run(ctx context.Context) error {
	if err := l.init(); err != nil {
		return err
	}
	for {
		if err := l.Once(ctx); err != nil && ctx.Err() == nil {
			l.Log.Warn("copying the usage limits failed; trying again", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(l.Interval):
		}
	}
}
