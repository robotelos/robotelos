// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// statText is the text of /proc/77/stat. Field 3 is the state and field 22 the start time.
func statText(state string, started int) string {
	return fmt.Sprintf("77 (robotelos (as) x) %s 1 77 77 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 9 0 %d 1 2 3", state, started)
}

func TestThePausedServerMustStayPaused(t *testing.T) {
	paused := readProcessState(statText("T", 4711))
	if paused != (processState{"T", "4711"}) {
		t.Errorf("state = %v", paused)
	}
	if err := stayedPaused(paused, paused); err != nil {
		t.Error(err)
	}
	for name, after := range map[string]string{
		"goes on": statText("S", 4711), "runs": statText("R", 4711), "ended": statText("Z", 4711),
		"another process": statText("T", 4712), "no process": "",
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, stayedPaused(paused, readProcessState(after)), proofMissing, "did not stay paused")
		})
	}
	wantProblem(t, stayedPaused(processState{}, processState{}), proofMissing, "did not stay paused")
}

func TestWaitingEndsWithTheConditionOrTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := waitUntil("it did not come", 5*time.Second, func() (bool, error) { return time.Since(start) >= 2*time.Second, nil }); err != nil {
			t.Error(err)
		}
		if waited := time.Since(start); waited > 2200*time.Millisecond {
			t.Errorf("it took %v", waited)
		}
		start = time.Now()
		wantProblem(t, waitUntil("it did not come", 5*time.Second, func() (bool, error) { return false, nil }), proofMissing, "it did not come within 5s")
		if waited := time.Since(start); waited > 5200*time.Millisecond {
			t.Errorf("it gave up after %v", waited)
		}
		start = time.Now()
		broken := errors.New("it cannot be read")
		if err := waitUntil("it did not come", 5*time.Second, func() (bool, error) { return false, broken }); !errors.Is(err, broken) || time.Since(start) > 0 {
			t.Errorf("error = %v after %v, want at once %v", err, time.Since(start), broken)
		}
	})
}
