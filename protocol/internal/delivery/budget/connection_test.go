// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package budget

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestConnectionQueueReservesUntilRelease(t *testing.T) {
	q := NewConnectionQueue(10)
	if !q.Reserve(6) || q.Used() != 6 {
		t.Fatalf("reserve 6: used = %d", q.Used())
	}
	if q.Reserve(5) {
		t.Fatal("reservation exceeding the connection budget succeeded")
	}
	if !q.Release(4) {
		t.Fatal("valid release was refused")
	}
	if q.Used() != 2 {
		t.Fatalf("used after release = %d, want 2", q.Used())
	}
	if !q.Reserve(8) || q.Used() != 10 {
		t.Fatalf("reservation after release: used = %d, want 10", q.Used())
	}
}

func TestConcurrentConnectionQueueReservationsStayWithinLimit(t *testing.T) {
	const limit = 100
	q := NewConnectionQueue(limit)
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 100 {
		wg.Go(func() {
			if q.Reserve(10) {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if got := q.Used(); got != limit {
		t.Fatalf("used after concurrent reservations = %d, want %d", got, limit)
	}
	if got := accepted.Load(); got != 10 {
		t.Fatalf("accepted concurrent reservations = %d, want 10", got)
	}
	if !q.Release(limit) {
		t.Fatal("valid final release was refused")
	}
	if got := q.Used(); got != 0 {
		t.Fatalf("used after release = %d, want 0", got)
	}
}

func TestConnectionQueueRefusesReleaseUnderflow(t *testing.T) {
	q := NewConnectionQueue(10)
	if q.Release(1) {
		t.Fatal("release without a reservation succeeded")
	}
	if !q.Reserve(4) || q.Release(5) {
		t.Fatal("release larger than the outstanding charge succeeded")
	}
	if got := q.Used(); got != 4 {
		t.Fatalf("used after refused release = %d, want 4", got)
	}
}

func TestChildConnectionQueueChargesAndReleasesParent(t *testing.T) {
	process := NewConnectionQueue(10)
	first := NewChildConnectionQueue(8, process)
	second := NewChildConnectionQueue(8, process)
	if !first.Reserve(6) || process.Used() != 6 {
		t.Fatalf("first child reservation failed: child=%d process=%d", first.Used(), process.Used())
	}
	if second.Reserve(5) {
		t.Fatal("reservation over the shared process budget succeeded")
	}
	if got := second.Used(); got != 0 {
		t.Fatalf("failed reservation retained child bytes: %d", got)
	}
	if !first.Release(6) || first.Used() != 0 || process.Used() != 0 {
		t.Fatalf("child release did not clear both budgets: child=%d process=%d", first.Used(), process.Used())
	}
}

func TestChildConnectionQueueIdentifiesRejectingLimit(t *testing.T) {
	process := NewConnectionQueue(10)
	child := NewChildConnectionQueue(5, process)
	if ok, reason := child.ReserveWithReason(6); ok || reason != "connection_budget" {
		t.Fatalf("local rejection = (%v, %q), want connection_budget", ok, reason)
	}
	other := NewChildConnectionQueue(10, process)
	if !other.Reserve(6) {
		t.Fatal("could not fill shared process budget")
	}
	if ok, reason := child.ReserveWithReason(5); ok || reason != "process_budget" {
		t.Fatalf("process rejection = (%v, %q), want process_budget", ok, reason)
	}
}

func TestConcurrentChildReservationsStayWithinParentLimit(t *testing.T) {
	const limit = 100
	process := NewConnectionQueue(limit)
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 100 {
		wg.Go(func() {
			child := NewChildConnectionQueue(10, process)
			if child.Reserve(10) {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if got := process.Used(); got != limit {
		t.Fatalf("process queue used = %d, want %d", got, limit)
	}
	if got := accepted.Load(); got != limit/10 {
		t.Fatalf("accepted concurrent child reservations = %d, want %d", got, limit/10)
	}
}
