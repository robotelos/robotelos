// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestResourceIDIsGeneratedByTheServerAndStableOnRetry(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 4)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "activation", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, fresh, err := s.Reserve(scope.Owner, req)
	if err != nil || !fresh {
		t.Fatalf("reserve: fresh=%t err=%v", fresh, err)
	}
	id := a.ResourceID()
	raw, found := strings.CutPrefix(id, "rbt-lab-")
	if decoded, err := hex.DecodeString(raw); !found || err != nil || len(decoded) != 16 {
		t.Fatalf("resource ID %q is not rbt-, the installation, - and 16 random bytes in hex", id)
	}
	if id == req.ID {
		t.Fatal("resource ID repeats the caller's activation ID")
	}
	replay, fresh, err := s.Reserve(scope.Owner, req)
	if err != nil || fresh || replay.ResourceID() != id {
		t.Fatalf("exact retry: fresh=%t resource=%q err=%v", fresh, replay.ResourceID(), err)
	}

	if err := a.Remove(t.Context(), &allocationInventory{}); err != nil {
		t.Fatal(err)
	}
	next := req
	next.ID = "next"
	b, fresh, err := s.Reserve(scope.Owner, next)
	if err != nil || !fresh {
		t.Fatalf("second reserve: fresh=%t err=%v", fresh, err)
	}
	if b.ResourceID() == id || b.ResourceID() == next.ID {
		t.Fatalf("second resource ID %q reuses an earlier or caller ID", b.ResourceID())
	}
}

// channelInventory models a provider that holds several channels and attaches none. Removing a
// channel deletes only that name.
type channelInventory struct {
	channels map[string]bool
	bridge   []string // the channels in the call
	touched  []string
}

func (c *channelInventory) create(_ context.Context, id string) error {
	c.channels[id] = true
	return nil
}

func (c *channelInventory) Remove(_ context.Context, id string) error {
	c.touched = append(c.touched, id)
	delete(c.channels, id)
	return nil
}

func (c *channelInventory) Exists(_ context.Context, id string) (bool, error) {
	c.touched = append(c.touched, id)
	return c.channels[id], nil
}

func (c *channelInventory) Attach(_ context.Context, _, id string) error {
	c.touched = append(c.touched, id)
	return errors.New("provider refused attachment")
}

func (c *channelInventory) Members(context.Context, string) ([]string, error) {
	return slices.DeleteFunc(slices.Clone(c.bridge), func(id string) bool { return !c.channels[id] }), nil
}

func TestRemoveNeverTouchesAForeignChannelNamedLikeTheActivation(t *testing.T) {
	synctest.Test(t, testRemoveNeverTouchesAForeignChannelNamedLikeTheActivation)
}

func testRemoveNeverTouchesAForeignChannelNamedLikeTheActivation(t *testing.T) {
	t.Helper()
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "chosen-by-caller", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	provider := &channelInventory{channels: map[string]bool{req.ID: true}, bridge: []string{req.ID}}
	if err := a.AllocateResource(t.Context(), provider, provider.create); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AttachMedia(t.Context(), "human", provider); err == nil {
		t.Fatal("refused attachment opened media")
	}
	if !provider.channels[req.ID] {
		t.Fatal("cleanup deleted a foreign channel named like the activation")
	}
	if provider.channels[a.ResourceID()] || a.State() != Ended {
		t.Fatalf("own resource present=%t state=%s", provider.channels[a.ResourceID()], a.State())
	}
	if i := slices.IndexFunc(provider.touched, func(id string) bool { return id != a.ResourceID() }); i >= 0 {
		t.Fatalf("provider call %d used %q, want only %q", i, provider.touched[i], a.ResourceID())
	}
}
