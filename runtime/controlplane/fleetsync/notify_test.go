//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/testkit"
)

// bump changes a fleet's revision the way the reconciler does, in a transaction of its own.
func bump(t *testing.T, e *platformtest.Env, fleetID string) {
	t.Helper()
	e.Exec(`UPDATE fleet_revisions SET revision = revision + 1 WHERE fleet_id = $1`, fleetID)
}

// notifying starts the coordinator's notification listener and stops it with the test. Polling and
// the safety read are set far apart, so that a fast wake can only come from a notification.
func notifying(t *testing.T, s *stack.Stack, safety time.Duration) {
	t.Helper()
	s.Coordinator.SetPollInterval(time.Hour)
	s.Coordinator.SetSafetyInterval(safety)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := s.Coordinator.StartNotifications(ctx); err != nil {
		t.Fatalf("StartNotifications: %v", err)
	}
}

type waitResult struct {
	rev int64
	err error
	at  time.Time
}

func waitAsync(s *stack.Stack, fleetID string, after int64, maxWait time.Duration) <-chan waitResult {
	out := make(chan waitResult, 1)
	go func() {
		rev, err := s.Coordinator.WaitRevision(context.Background(), fleetID, after, maxWait)
		out <- waitResult{rev, err, time.Now()}
	}()
	return out
}

func TestAWaitingFleetIsWokenByTheNotificationAndNotByPolling(t *testing.T) {
	s := stack.New(t)
	f := s.Env.NewFleet("nonprod")
	notifying(t, s, time.Hour)
	got := waitAsync(s, f.ID, 0, 30*time.Second)
	time.Sleep(300 * time.Millisecond) // the waiter is waiting
	changed := time.Now()
	bump(t, s.Env, f.ID)
	select {
	case r := <-got:
		if r.err != nil || r.rev != 1 {
			t.Fatalf("WaitRevision = %d, %v, want revision 1", r.rev, r.err)
		}
		if d := r.at.Sub(changed); d > 2*time.Second {
			t.Fatalf("the wake took %v: with polling and the safety read an hour apart only a notification can be that fast", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a revision change did not wake the waiting fleet")
	}
}

func TestAWaitReturnsAtOnceWhenTheRevisionIsAlreadyAhead(t *testing.T) {
	s := stack.New(t)
	f := s.Env.NewFleet("nonprod")
	notifying(t, s, time.Hour)
	bump(t, s.Env, f.ID)
	start := time.Now()
	rev, err := s.Coordinator.WaitRevision(s.Env.Ctx(), f.ID, 0, 30*time.Second)
	if err != nil || rev != 1 || time.Since(start) > time.Second {
		t.Fatalf("WaitRevision = %d, %v after %v, want 1 at once", rev, err, time.Since(start))
	}
}

func TestAChangeOfAnotherFleetDoesNotWakeAWaitingFleet(t *testing.T) {
	s := stack.New(t)
	a, b := s.Env.NewFleet("nonprod"), s.Env.NewFleet("nonprod")
	notifying(t, s, time.Hour)
	got := waitAsync(s, a.ID, 0, 1500*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	bump(t, s.Env, b.ID)
	r := <-got
	if r.err != nil || r.rev != 0 {
		t.Fatalf("fleet A = %d, %v, want its own unchanged revision 0 after the wait", r.rev, r.err)
	}
}

func TestManyWaitersOnTheSameFleetAreAllWoken(t *testing.T) {
	s := stack.New(t)
	f := s.Env.NewFleet("nonprod")
	notifying(t, s, time.Hour)
	var all []<-chan waitResult
	for range 25 {
		all = append(all, waitAsync(s, f.ID, 0, 30*time.Second))
	}
	time.Sleep(300 * time.Millisecond)
	bump(t, s.Env, f.ID)
	for i, ch := range all {
		select {
		case r := <-ch:
			if r.err != nil || r.rev != 1 {
				t.Fatalf("waiter %d = %d, %v", i, r.rev, r.err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("waiter %d was not woken", i)
		}
	}
}

func TestAChangeDuringALostListenerIsFoundByTheSafetyReadAndNotificationsResume(t *testing.T) {
	s := stack.New(t)
	f := s.Env.NewFleet("nonprod")
	notifying(t, s, 400*time.Millisecond)
	waitForListener(t, s.Env)

	// Break the listener's connection, then change the revision while nobody listens.
	s.Env.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE query LIKE 'LISTEN%' AND pid <> pg_backend_pid()`)
	bump(t, s.Env, f.ID)
	rev, err := s.Coordinator.WaitRevision(s.Env.Ctx(), f.ID, 0, 10*time.Second)
	if err != nil || rev != 1 {
		t.Fatalf("a change during a lost listener = %d, %v, want it found", rev, err)
	}

	// The listener comes back by itself, and a later change wakes a waiter quickly again.
	waitForListener(t, s.Env)
	s.Coordinator.SetSafetyInterval(time.Hour)
	got := waitAsync(s, f.ID, 1, 30*time.Second)
	time.Sleep(300 * time.Millisecond)
	changed := time.Now()
	bump(t, s.Env, f.ID)
	select {
	case r := <-got:
		if r.err != nil || r.rev != 2 || r.at.Sub(changed) > 3*time.Second {
			t.Fatalf("after the listener returned = %d, %v after %v", r.rev, r.err, r.at.Sub(changed))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("notifications did not resume after the listener reconnected")
	}
}

func waitForListener(t *testing.T, e *platformtest.Env) {
	t.Helper()
	testkit.WaitFor(t, 15*time.Second, func() bool {
		return e.Count(`SELECT count(*) FROM pg_stat_activity WHERE query LIKE 'LISTEN%' AND pid <> pg_backend_pid() AND datname = current_database()`) == 1
	}, "the coordinator is not listening")
}
