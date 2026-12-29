// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"
	"time"
)

// A pass that hangs is seen while other passes come and go (robotelos/robotelos#1054): the watchdog reads the longest one.
func TestTheLongestRunningPassIsReported(t *testing.T) {
	e := &Engine{}
	endHung := e.passes.begin()
	time.Sleep(20 * time.Millisecond)
	for range 3 {
		end := e.passes.begin()
		if d, running := e.PassRunningFor(); !running || d < 20*time.Millisecond {
			t.Errorf("with a pass that hangs = %v, %v", d, running)
		}
		end()
	}
	if d, running := e.PassRunningFor(); !running || d < 20*time.Millisecond {
		t.Errorf("after the others ended = %v, %v", d, running)
	}
	endHung()
	if d, running := e.PassRunningFor(); running || d != 0 {
		t.Errorf("after every pass ended = %v, %v", d, running)
	}
}
