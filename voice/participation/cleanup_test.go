// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

type fakeInventory struct {
	id      string
	present bool
	err     error
}

func (f *fakeInventory) Remove(_ context.Context, id string) error {
	f.id = id
	return context.DeadlineExceeded
}

func (f *fakeInventory) Exists(_ context.Context, id string) (bool, error) {
	if id != f.id {
		return false, errors.New("lookup used different resource identity")
	}
	return f.present, f.err
}

func TestCleanupUsesProviderEvidenceAfterLostRemoveReply(t *testing.T) {
	synctest.Test(t, testCleanupUsesProviderEvidenceAfterLostRemoveReply)
}

func testCleanupUsesProviderEvidenceAfterLostRemoveReply(t *testing.T) {
	t.Helper()
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "stable-resource", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	allocated(t, a)
	time.Sleep(settled)
	inventory := &fakeInventory{err: errors.New("provider unreachable")}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := a.Remove(ctx, inventory); !errors.Is(err, ErrCleanupUnconfirmed) {
		t.Fatalf("want unknown cleanup, got %v", err)
	}
	next := req
	next.ID = "next"
	if _, _, err = s.Reserve(scope.Owner, next); !errors.Is(err, ErrBusy) {
		t.Fatalf("released resource without evidence: %v", err)
	}
	inventory.err = nil
	if err := a.Remove(t.Context(), inventory); err != nil {
		t.Fatal(err)
	}
	if inventory.id != a.ResourceID() || a.State() != Ended {
		t.Fatalf("id=%q state=%s", inventory.id, a.State())
	}
	if _, fresh, err := s.Reserve(scope.Owner, next); err != nil || !fresh {
		t.Fatalf("fresh=%t err=%v after confirmed absence", fresh, err)
	}
}

type fakeBridgeAttachment struct {
	fakeInventory
	attach func(context.Context, string, string) error
	bridge []string // who is in the call
}

func (b *fakeBridgeAttachment) Attach(ctx context.Context, bridge, id string) error {
	if err := b.attach(ctx, bridge, id); err != nil {
		return err
	}
	b.bridge = append(b.bridge, id)
	return nil
}

// Members leaves out the one resource that was removed.
func (b *fakeBridgeAttachment) Members(context.Context, string) ([]string, error) {
	return slices.DeleteFunc(slices.Clone(b.bridge), func(id string) bool { return id == b.id }), nil
}

func TestAttachMediaFencesRevocationAndCompensates(t *testing.T) {
	synctest.Test(t, testAttachMediaFencesRevocationAndCompensates)
}

func testAttachMediaFencesRevocationAndCompensates(t *testing.T) {
	t.Helper()
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "stable-resource", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	bridge := &fakeBridgeAttachment{attach: func(ctx context.Context, bridge, id string) error {
		calls++
		if bridge != "human-bridge" || id != a.ResourceID() {
			t.Fatalf("attached bridge=%q resource=%q", bridge, id)
		}
		if _, err := openMedia(a); !errors.Is(err, ErrBusy) {
			t.Fatalf("media opened during provider attach: %v", err)
		}
		if _, err := s.Consent(scope.Other, false); err != nil || ctx.Err() == nil {
			t.Fatalf("revocation did not cancel provider context: consent=%v context=%v", err, ctx.Err())
		}
		return nil
	}}
	if media, err := a.AttachMedia(t.Context(), "human-bridge", bridge); media != nil || !errors.Is(err, ErrDenied) || calls != 0 {
		t.Fatalf("attached before announcement: media=%v calls=%d err=%v", media, calls, err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	allocated(t, a)
	if media, err := a.AttachMedia(t.Context(), "human-bridge", bridge); media != nil || !errors.Is(err, ErrStale) {
		t.Fatalf("late provider success reopened media: media=%v err=%v", media, err)
	}
	if bridge.id != a.ResourceID() || a.State() != Ended || calls != 1 {
		t.Fatalf("attach compensation: id=%q state=%s calls=%d", bridge.id, a.State(), calls)
	}
}
