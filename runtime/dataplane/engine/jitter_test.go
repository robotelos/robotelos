// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"
	"time"
)

// The delay of a slot's run is the same on every engine, within the jitter, below the period, and spread over the range.
func TestTheJitterOfASlotIsDerivedBoundedAndSpread(t *testing.T) {
	seen := map[time.Duration]bool{}
	for n := int64(1); n <= 200; n++ {
		d := jitterOf("std_a", n, time.Minute, 24*time.Hour)
		if d != jitterOf("std_a", n, time.Minute, 24*time.Hour) {
			t.Fatalf("slot %d has two delays", n)
		}
		if d < 0 || d > time.Minute {
			t.Fatalf("slot %d is delayed %v, beyond the jitter", n, d)
		}
		seen[d] = true
	}
	if len(seen) < 30 {
		t.Errorf("200 slots got only %d different delays: not spread", len(seen))
	}
	if d := jitterOf("std_a", 1, time.Hour, 10*time.Second); d >= 10*time.Second {
		t.Errorf("a delay of %v is not below a period of 10s", d)
	}
	if jitterOf("std_a", 1, 0, time.Hour) != 0 || jitterOf("std_a", 1, time.Minute, time.Second) != 0 {
		t.Error("no jitter, or a period of a second, still delays")
	}
	if jitterOf("std_a", 7, time.Minute, time.Hour) == jitterOf("std_b", 7, time.Minute, time.Hour) &&
		jitterOf("std_a", 8, time.Minute, time.Hour) == jitterOf("std_b", 8, time.Minute, time.Hour) {
		t.Error("two goals get the same delays: the jitter does not spread goals that fall due at once")
	}
}
