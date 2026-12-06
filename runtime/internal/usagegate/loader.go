// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagegate

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Source is where the limit state is stored for this process: the data database, which the fleet agent keeps current.
type Source interface {
	// Snapshot returns the state, the time the control plane computed it, and false when none was stored yet.
	Snapshot(ctx context.Context) (Limits, time.Time, bool, error)
}

// Loader copies the stored state into the Table until its context ends. A source that fails leaves the state the table has;
// the table distrusts it when it grows too old.
type Loader struct {
	Source Source
	Table  *Table
	// Interval is the wait between reads; zero selects five seconds.
	Interval time.Duration
	// OnError is called with each failed read; it may be nil.
	OnError func(error)
}

// Once reads the source and installs what it holds.
func (l *Loader) Once(ctx context.Context) error {
	if l.Source == nil || l.Table == nil {
		return errors.New("usagegate: a loader needs a source and a table")
	}
	state, at, found, err := l.Source.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("usagegate: read the limit state: %w", err)
	}
	if found {
		l.Table.ReplaceAt(state, at)
	}
	return nil
}

// Run reads until ctx ends and returns the error of the context.
func (l *Loader) Run(ctx context.Context) error {
	if l.Source == nil || l.Table == nil {
		return errors.New("usagegate: a loader needs a source and a table")
	}
	interval := l.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	for {
		if err := l.Once(ctx); err != nil && l.OnError != nil && ctx.Err() == nil {
			l.OnError(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
