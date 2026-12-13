// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"testing"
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
	scope := binding()
	s, err := New(t.Context(), scope, time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "stable-resource", Scope: scope, ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	inventory := &fakeInventory{err: errors.New("provider unreachable")}
	if err := a.Remove(t.Context(), inventory); !errors.Is(err, ErrCleanupUnconfirmed) {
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
	if inventory.id != req.ID || a.State() != Ended {
		t.Fatalf("id=%q state=%s", inventory.id, a.State())
	}
	if _, fresh, err := s.Reserve(scope.Owner, next); err != nil || !fresh {
		t.Fatalf("fresh=%t err=%v after confirmed absence", fresh, err)
	}
}
