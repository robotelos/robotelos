// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"testing"
	"time"
)

func TestAnOpenIntervalCountsUpToNow(t *testing.T) {
	var p presence
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if got := p.total(t0); got != 0 {
		t.Fatalf("an empty call has length %v", got)
	}
	p.enter(t0)
	if got := p.total(t0.Add(90 * time.Second)); got != 90*time.Second {
		t.Fatalf("a person in the call for 90 s: length %v", got)
	}
	if got := p.total(t0.Add(-time.Second)); got != 0 {
		t.Fatalf("a clock that went back must not make a negative length, got %v", got)
	}
	p.leave(t0.Add(time.Minute))
	if got := p.total(t0.Add(time.Hour)); got != time.Minute {
		t.Fatalf("after the person left the length is fixed at 60 s, got %v", got)
	}
}
