// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"time"
)

// Tick is one send on the schedule. Intended is when it was meant to happen, and is the origin
// of the latency measured at the receiver: a stall of the server then shows as latency of the
// sends behind it, as the user's wait did, instead of being hidden by a generator that waited
// for the answer before it sent the next request (coordinated omission).
type Tick struct {
	Index    int
	Intended time.Time
}

// PaceStats is what Pace observed about itself.
type PaceStats struct {
	Ticks  int
	MaxLag time.Duration // the largest delay of a tick behind its intended time
}

// Pace runs fn for n ticks at a fixed interval, the first at once. A tick that is late because
// an earlier fn took long is not dropped and the interval is not stretched: it runs as soon as
// it can, and the schedule catches up. Pace returns at the first error from fn, or when ctx ends.
func Pace(ctx context.Context, n int, interval time.Duration, fn func(context.Context, Tick) error) (PaceStats, error) {
	var st PaceStats
	start := time.Now()
	for i := range n {
		intended := start.Add(time.Duration(i) * interval)
		if d := time.Until(intended); d > 0 {
			t := time.NewTimer(d)
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return st, ctx.Err()
			}
		} else if err := ctx.Err(); err != nil {
			return st, err
		}
		st.MaxLag = max(st.MaxLag, time.Since(intended))
		st.Ticks++
		if err := fn(ctx, Tick{Index: i, Intended: intended}); err != nil {
			return st, err
		}
	}
	return st, nil
}
