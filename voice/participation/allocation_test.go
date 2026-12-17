// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

type allocationInventory struct {
	present bool
	removes int
	ids     []string
}

func (f *allocationInventory) Exists(_ context.Context, id string) (bool, error) {
	f.ids = append(f.ids, id)
	return f.present, nil
}

func (f *allocationInventory) Remove(_ context.Context, id string) error {
	f.ids = append(f.ids, id)
	f.removes++
	f.present = false
	return nil
}

func reserveForAllocation(t *testing.T) (*Session, Request, *Activation) {
	t.Helper()
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "assistant", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, fresh, err := s.Reserve(scope.Owner, req)
	if err != nil || !fresh {
		t.Fatalf("reserve: fresh=%t err=%v", fresh, err)
	}
	return s, req, a
}

func TestAllocationRequiresAnnouncementAndCannotRunTwice(t *testing.T) {
	_, req, a := reserveForAllocation(t)
	inventory := &allocationInventory{}
	var calls int
	create := func(_ context.Context, id string) error {
		calls++
		if id != a.ResourceID() || id == req.ID {
			t.Fatalf("allocation used %q, want resource ID %q", id, a.ResourceID())
		}
		return nil
	}
	if err := a.AllocateResource(t.Context(), inventory, create); !errors.Is(err, ErrDenied) || calls != 0 {
		t.Fatalf("allocation before announcement: calls=%d err=%v", calls, err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	if err := a.AllocateResource(t.Context(), inventory, create); err != nil {
		t.Fatal(err)
	}
	if err := a.AllocateResource(t.Context(), inventory, create); !errors.Is(err, ErrBusy) || calls != 1 {
		t.Fatalf("duplicate allocation: calls=%d err=%v", calls, err)
	}
}

func TestLostAllocationReplyKeepsReservationUntilLateResourceIsRemoved(t *testing.T) {
	synctest.Test(t, testLostAllocationReplyKeepsReservationUntilLateResourceIsRemoved)
}

func testLostAllocationReplyKeepsReservationUntilLateResourceIsRemoved(t *testing.T) {
	t.Helper()
	s, req, a := reserveForAllocation(t)
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	inventory := &allocationInventory{}
	cleanup, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := a.AllocateResource(cleanup, inventory, func(context.Context, string) error {
		return context.DeadlineExceeded
	})
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrCleanupUnconfirmed) {
		t.Fatalf("unknown allocation: %v", err)
	}
	next := req
	next.ID = "next"
	if _, _, err := s.Reserve(req.Scope.Owner, next); !errors.Is(err, ErrBusy) {
		t.Fatalf("negative lookup released an uncertain reservation: %v", err)
	}
	if inventory.removes != 1 || a.State() != Closing {
		t.Fatalf("before late commit: removes=%d state=%s", inventory.removes, a.State())
	}

	inventory.present = true
	if err := a.Remove(t.Context(), inventory); err != nil {
		t.Fatal(err)
	}
	if inventory.removes != 2 || inventory.present || a.State() != Ended {
		t.Fatalf("late commit cleanup: removes=%d present=%t state=%s", inventory.removes, inventory.present, a.State())
	}
	for _, id := range inventory.ids {
		if id != a.ResourceID() {
			t.Fatalf("cleanup used %q, want %q", id, a.ResourceID())
		}
	}
	if _, fresh, err := s.Reserve(req.Scope.Owner, next); err != nil || !fresh {
		t.Fatalf("reserve after cleanup: fresh=%t err=%v", fresh, err)
	}
}

func TestRemovalDuringAllocationCancelsAndWaitsForProvider(t *testing.T) {
	synctest.Test(t, testRemovalDuringAllocationCancelsAndWaitsForProvider)
}

func testRemovalDuringAllocationCancelsAndWaitsForProvider(t *testing.T) {
	t.Helper()
	_, _, a := reserveForAllocation(t)
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	inventory := &allocationInventory{}
	err := a.AllocateResource(t.Context(), inventory, func(ctx context.Context, _ string) error {
		if _, openErr := openMedia(a); !errors.Is(openErr, ErrBusy) {
			t.Fatalf("media opened during allocation: %v", openErr)
		}
		if removeErr := a.Remove(t.Context(), inventory); !errors.Is(removeErr, ErrBusy) {
			t.Fatalf("cleanup overlapped allocation: %v", removeErr)
		}
		if ctx.Err() == nil || inventory.removes != 0 {
			t.Fatalf("cleanup did not cancel before waiting: context=%v removes=%d", ctx.Err(), inventory.removes)
		}
		inventory.present = true
		return nil
	})
	if !errors.Is(err, ErrStale) || inventory.removes != 1 || inventory.present || a.State() != Ended {
		t.Fatalf("late success: err=%v removes=%d present=%t state=%s", err, inventory.removes, inventory.present, a.State())
	}
}
