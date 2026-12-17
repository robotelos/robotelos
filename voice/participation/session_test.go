// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func binding() Scope {
	return Scope{
		Call: "call", Owner: Subject{Tenant: "tenant", Principal: "owner"},
		Other: Subject{Tenant: "guest", Principal: "other"}, Agent: "agent-release", Audience: "shared",
	}
}

func allowBoth(tb testing.TB, s *Session, scope Scope) uint64 {
	tb.Helper()
	if _, err := s.Consent(scope.Owner, true); err != nil {
		tb.Fatal(err)
	}
	revision, err := s.Consent(scope.Other, true)
	if err != nil {
		tb.Fatal(err)
	}
	return revision
}

func TestReserveRequiresBindingAndCurrentConsent(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 8)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{ID: "first", Scope: scope, Grant: "grant"}
	if _, _, err = s.Reserve(scope.Owner, request); !errors.Is(err, ErrDenied) {
		t.Fatalf("unconsented reserve: %v", err)
	}
	request.ConsentRevision = allowBoth(t, s, scope)
	for _, change := range []func(*Scope){
		func(s *Scope) { s.Call = "wrong-call" }, func(s *Scope) { s.Agent = "wrong-agent" },
		func(s *Scope) { s.Audience = "private" }, func(s *Scope) { s.Owner.Tenant = "wrong-tenant" },
	} {
		wrong := request
		change(&wrong.Scope)
		if _, _, err = s.Reserve(scope.Owner, wrong); !errors.Is(err, ErrDenied) {
			t.Fatalf("mismatched scope: %v", err)
		}
	}
	if _, _, err = s.Reserve(scope.Other, request); !errors.Is(err, ErrDenied) {
		t.Fatalf("other party reserve: %v", err)
	}
	if _, fresh, err := s.Reserve(scope.Owner, request); err != nil || !fresh {
		t.Fatalf("valid reserve: fresh=%t %v", fresh, err)
	}
	wrong := request
	wrong.ConsentRevision++
	if _, _, err = s.Reserve(scope.Owner, wrong); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting retry: %v", err)
	}
}

func TestDuplicateActivationRevocationAndConfirmedCleanup(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "activation", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	var first atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			a, fresh, err := s.Reserve(scope.Owner, req)
			if err != nil || a.State() != Reserved {
				t.Errorf("reserve: %v", err)
				return
			}
			if fresh {
				first.Add(1)
			}
		})
	}
	wg.Wait()
	if first.Load() != 1 {
		t.Fatalf("%d resource reservations", first.Load())
	}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openMedia(a); !errors.Is(err, ErrDenied) {
		t.Fatalf("opened without announcement: %v", err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	ctx, err := openMedia(a)
	if err != nil || a.State() != Active {
		t.Fatalf("open media: %v", err)
	}
	if _, err = s.Consent(scope.Other, false); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || a.State() != Closing {
		t.Fatal("revocation left media running")
	}
	if _, err = openMedia(a); !errors.Is(err, ErrStale) {
		t.Fatalf("late provider callback: %v", err)
	}

	next := Request{ID: "next", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	if _, _, err = s.Reserve(scope.Owner, next); !errors.Is(err, ErrBusy) {
		t.Fatalf("released before cleanup: %v", err)
	}
	if err := a.Remove(t.Context(), &allocationInventory{}); err != nil {
		t.Fatal(err)
	}
	replay, fresh, err := s.Reserve(scope.Owner, req)
	if err != nil || fresh || replay != a || replay.State() != Ended {
		t.Fatalf("ended receipt: %v", err)
	}
	b, _, err := s.Reserve(scope.Owner, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Remove(t.Context(), &allocationInventory{}); err != nil {
		t.Fatal(err)
	}
	if err := b.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	if _, err = openMedia(b); err != nil {
		t.Fatalf("stale removal affected new activation: %v", err)
	}
}

func TestHangupFencesPendingOpen(t *testing.T) {
	ctx, hangup := context.WithCancel(t.Context())
	defer hangup()
	scope := binding()
	s, err := New(ctx, scope, newMemory(t), "lab", time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "activation", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	hangup()
	if _, err = openMedia(a); !errors.Is(err, ErrStale) {
		t.Fatalf("late open: %v", err)
	}
	if a.Lifetime().Err() == nil {
		t.Fatal("provider preparation survived hang-up")
	}
}

func TestLeaseExpiryRetainsReservationForCleanup(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", 20*time.Millisecond, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "first", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.Lifetime().Done():
	case <-time.After(time.Second):
		t.Fatal("lease did not expire")
	}
	if !errors.Is(a.Lifetime().Err(), context.DeadlineExceeded) || a.State() != Closing {
		t.Fatal("wrong expired state")
	}
	req.ID = "second"
	if _, _, err = s.Reserve(scope.Owner, req); !errors.Is(err, ErrBusy) {
		t.Fatalf("allocated over an unconfirmed cleanup: %v", err)
	}
}

func TestMembershipChangeFencesOldLeaseAndRequiresNewConsent(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "first", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	if _, err := openMedia(a); err != nil {
		t.Fatal(err)
	}
	next := Subject{Tenant: "guest", Principal: "replacement"}
	revision, err := s.ReplaceOther(scope.Other, next, req.ConsentRevision)
	if err != nil {
		t.Fatal(err)
	}
	if a.Lifetime().Err() == nil {
		t.Fatal("membership changed while old lease stayed open")
	}
	if _, err = s.ReplaceOther(next, scope.Other, req.ConsentRevision); !errors.Is(err, ErrStale) {
		t.Fatalf("stale membership event: %v", err)
	}
	if _, err = s.Consent(scope.Other, true); !errors.Is(err, ErrDenied) {
		t.Fatalf("old participant consent: %v", err)
	}
	replay, fresh, err := s.Reserve(scope.Owner, req)
	if err != nil || fresh || replay != a || replay.State() != Closing {
		t.Fatalf("old intent receipt: %v", err)
	}
	if err := a.Remove(t.Context(), &allocationInventory{}); err != nil {
		t.Fatal(err)
	}
	req.ID = "second"
	req.Scope.Other = next
	req.ConsentRevision = revision
	if _, _, err = s.Reserve(scope.Owner, req); !errors.Is(err, ErrDenied) {
		t.Fatalf("consent carried to the replacement: %v", err)
	}
	req.ConsentRevision, err = s.Consent(next, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, fresh, err = s.Reserve(scope.Owner, req); err != nil || !fresh {
		t.Fatalf("new admissible intent: %v", err)
	}
}
