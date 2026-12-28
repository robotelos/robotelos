// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"errors"
	"testing"
	"time"
)

// The pause before a lost call is sent again: none for the first, then doubled up to a bound; a message has its own steps, and a question
// and a progress line wait for nothing.
func TestThePauseBeforeAnotherTryGrowsAndIsBounded(t *testing.T) {
	for _, c := range []struct {
		capability, key string
		attempt         int
		age, want       time.Duration
	}{
		{"web.search", "c/x/a", 1, 0, 0},
		{"web.search", "c/x/a", 2, 0, time.Second},
		{"web.search", "c/x/a", 5, 0, 8 * time.Second},
		{"web.search", "c/x/a", 5, 3 * time.Second, 5 * time.Second},
		{"web.search", "c/x/a", 1000, 0, maxPause},
		{ReportCapability, "r/g/achieved", 0, 0, reportPauses[0]},
		{ReportCapability, "r/g/achieved", 1, 0, reportPauses[0]},
		{ReportCapability, "r/g/achieved", MaxReportAttempts - 1, 0, reportPauses[MaxReportAttempts-2]},
		{ReportCapability, reportOpenInput, 3, 0, 0},
		{ProgressCapability, "p/x", 3, 0, 0},
	} {
		if got := resendPause(op{Capability: c.capability, Key: c.key, Attempt: c.attempt, Age: c.age}); got != c.want {
			t.Errorf("%s %s after %d tries and %s = %s, want %s", c.capability, c.key, c.attempt, c.age, got, c.want)
		}
	}
	down := errors.New("down")
	for age, want := range map[time.Duration]time.Duration{0: time.Second, time.Minute: 30 * time.Second, time.Hour: maxPause} {
		var later *tryLater
		if err := lookLater(op{Key: "c/x/a", Age: age}, down); !errors.As(err, &later) || later.after != want || !errors.Is(err, down) {
			t.Errorf("a lookup that failed after %s is tried again with %v, want after %s", age, err, want)
		}
	}
}
