// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"math/rand/v2"
	"time"
)

// Backoff says how long a worker waits after its nth failure in a row, n counting from one. It is
// the policy of a worker that cannot reach its store: asking every poll interval turns an outage
// into a flood of failed calls and log lines, and a recovering database meets every worker at
// once.
type Backoff func(n int) time.Duration

// ExponentialBackoff doubles the wait from base up to ceiling and spreads each wait by jitter, a
// fraction between 0 and 1: 0.2 means up to 20 % shorter or longer. Workers that failed together
// then do not come back together.
func ExponentialBackoff(base, ceiling time.Duration, jitter float64) Backoff {
	return exponential(base, ceiling, jitter, rand.Float64)
}

// exponential is ExponentialBackoff with its source of randomness given, for tests.
func exponential(base, ceiling time.Duration, jitter float64, rnd func() float64) Backoff {
	return func(n int) time.Duration {
		d := base
		for i := 1; i < n && d < ceiling; i++ {
			d *= 2 // stops at the cap, so a long outage cannot overflow
		}
		d = min(d, ceiling)
		return time.Duration(float64(d) * (1 + jitter*(2*rnd()-1)))
	}
}
