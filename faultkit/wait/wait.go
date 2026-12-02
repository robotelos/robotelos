// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package wait has the two waits a fault test needs. Eventually waits for
// something that must happen after a failure (recovery, a retry succeeding);
// Consistently watches that something bad does not happen (a duplicate, a late
// commit). Both name what they wait for, so a failure says what was expected.
package wait

import (
	"testing"
	"time"
)

const poll = 5 * time.Millisecond

// Eventually fails the test unless cond returns true within the given time.
func Eventually(tb testing.TB, what string, within time.Duration, cond func() bool) {
	tb.Helper()
	deadline := time.Now().Add(within)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			tb.Fatalf("timed out after %v waiting for %s", within, what)
		}
		time.Sleep(poll)
	}
}

// Consistently fails the test if cond returns false at any point during d. It
// always takes d: use it only for the bounded window in which a failure would
// show, and say in the description what the window stands for.
func Consistently(tb testing.TB, what string, d time.Duration, cond func() bool) {
	tb.Helper()
	deadline := time.Now().Add(d)
	for {
		if !cond() {
			tb.Fatalf("%s did not hold for %v", what, d)
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(poll)
	}
}
