// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNewRefusesAnIncompleteBindingOrLimits(t *testing.T) {
	valid := binding()
	cases := map[string]func(*Scope, *context.Context, *time.Duration, *int){
		"nil context":       func(_ *Scope, ctx *context.Context, _ *time.Duration, _ *int) { *ctx = nil },
		"no call":           func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Call = "" },
		"no agent":          func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Agent = "" },
		"no audience":       func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Audience = "" },
		"owner tenant":      func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Owner.Tenant = "" },
		"owner principal":   func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Owner.Principal = "" },
		"other tenant":      func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Other.Tenant = "" },
		"other principal":   func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Other.Principal = "" },
		"owner is other":    func(s *Scope, _ *context.Context, _ *time.Duration, _ *int) { s.Other = s.Owner },
		"zero lease":        func(_ *Scope, _ *context.Context, lease *time.Duration, _ *int) { *lease = 0 },
		"negative lease":    func(_ *Scope, _ *context.Context, lease *time.Duration, _ *int) { *lease = -time.Second },
		"no receipt budget": func(_ *Scope, _ *context.Context, _ *time.Duration, receipts *int) { *receipts = 0 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			scope, ctx, lease, receipts := valid, t.Context(), time.Minute, 1
			change(&scope, &ctx, &lease, &receipts)
			if s, err := New(ctx, scope, lease, receipts); s != nil || !errors.Is(err, ErrDenied) {
				t.Fatalf("session=%v err=%v", s, err)
			}
		})
	}
	if s, err := New(t.Context(), valid, time.Minute, 1); s == nil || err != nil {
		t.Fatalf("valid binding: session=%v err=%v", s, err)
	}
}

func TestReplaceOtherRefusesTheOwnerAnInvalidOrAnUnchangedSubject(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	revision := allowBoth(t, s, scope)
	for name, next := range map[string]Subject{
		"owner":           scope.Owner,
		"no tenant":       {Principal: "replacement"},
		"no principal":    {Tenant: "guest"},
		"same as current": scope.Other,
	} {
		if got, err := s.ReplaceOther(scope.Other, next, revision); !errors.Is(err, ErrDenied) || got != revision {
			t.Fatalf("%s: revision=%d err=%v", name, got, err)
		}
	}
	// The refused events left the binding and both consents in place.
	req := Request{ID: "after-refusals", Scope: scope, ConsentRevision: revision}
	if _, fresh, err := s.Reserve(scope.Owner, req); err != nil || !fresh {
		t.Fatalf("reserve after refused replacements: fresh=%t err=%v", fresh, err)
	}
}

func TestConfirmAnnouncementAfterWithdrawnConsentIsStale(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "activation", Scope: scope, ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Consent(scope.Other, false); err != nil {
		t.Fatal(err)
	}
	if err := a.ConfirmAnnouncement(); !errors.Is(err, ErrStale) {
		t.Fatalf("announcement after withdrawn consent: %v", err)
	}
	if _, err := a.OpenMedia(); !errors.Is(err, ErrStale) {
		t.Fatalf("media after withdrawn consent: %v", err)
	}
}

func TestRemoveKeepsTheReservationWhileTheResourceStaysPresent(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "activation", Scope: scope, ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	stuck := &channelInventory{channels: map[string]bool{}}
	stuck.channels[a.ResourceID()] = true
	present := &stayingInventory{stuck}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	if err := a.Remove(ctx, present); !errors.Is(err, ErrCleanupUnconfirmed) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("remove with resource still present: %v", err)
	}
	if a.State() != Closing {
		t.Fatalf("state %s, want closing", a.State())
	}
	next := req
	next.ID = "next"
	if _, _, err := s.Reserve(scope.Owner, next); !errors.Is(err, ErrBusy) {
		t.Fatalf("reserve while the resource is present: %v", err)
	}
}

// stayingInventory accepts the delete but the resource stays observable.
type stayingInventory struct{ *channelInventory }

func (s *stayingInventory) Remove(_ context.Context, id string) error {
	s.touched = append(s.touched, id)
	return nil
}
