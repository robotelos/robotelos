//go:build devtools

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"time"
)

// WithOperationDelay makes the named operation (view, update or create) wait d before it starts,
// inside its span and its recorded duration, to see that a slow store is found
// (docs/architecture/benchmarks.md, "Judging a run"). The wait ends early with the context, with
// its error. It exists only in a build with the tag devtools.
func WithOperationDelay(operation string, d time.Duration) Option {
	return func(s *Store) {
		s.beforeOp = func(ctx context.Context, op string) error {
			if op != operation {
				return nil
			}
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}
