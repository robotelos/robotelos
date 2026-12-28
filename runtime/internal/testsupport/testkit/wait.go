// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package testkit holds helpers for tests. Production code must not import it.
package testkit

import (
	"fmt"
	"time"
)

// TB is the part of testing.TB that WaitFor uses.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	FailNow()
}

// WaitFor polls cond every 10ms until it returns true or timeout passes. On timeout it reports
// msg (or a default text) through tb.Errorf and calls tb.FailNow. cond runs on the caller's
// goroutine, so cond may call t.Fatal safely.
func WaitFor(tb TB, timeout time.Duration, cond func() bool, msg ...any) {
	tb.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			if len(msg) > 0 {
				tb.Errorf("%s", fmt.Sprint(msg...))
			} else {
				tb.Errorf("condition not met within %s", timeout)
			}
			tb.FailNow()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
