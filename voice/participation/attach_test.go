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

func TestAttachMediaAcceptsOneReadyResource(t *testing.T) {
	a := allocatedActivation(t)
	provider := &fakeBridgeAttachment{attach: func(context.Context, string, string) error {
		return nil
	}}
	if media, err := a.AttachMedia(t.Context(), "human", provider); err != nil || media.Err() != nil || a.State() != Active {
		t.Fatalf("ready resource: media=%v state=%s err=%v", media, a.State(), err)
	}
	if media, err := a.AttachMedia(t.Context(), "human", provider); media != nil || !errors.Is(err, ErrStale) {
		t.Fatalf("second attach: media=%v err=%v", media, err)
	}
}

func TestAttachMediaCompensatesProviderFailure(t *testing.T) {
	synctest.Test(t, testAttachMediaCompensatesProviderFailure)
}

func testAttachMediaCompensatesProviderFailure(t *testing.T) {
	t.Helper()
	a := allocatedActivation(t)
	refused := errors.New("provider refused attachment")
	provider := &fakeBridgeAttachment{}
	provider.attach = func(context.Context, string, string) error {
		if media, err := a.AttachMedia(t.Context(), "human", provider); media != nil || !errors.Is(err, ErrBusy) {
			t.Fatalf("overlapping attach: media=%v err=%v", media, err)
		}
		return refused
	}
	media, err := a.AttachMedia(t.Context(), "human", provider)
	if media != nil || !errors.Is(err, refused) || errors.Is(err, ErrCleanupUnconfirmed) {
		t.Fatalf("failed attach: media=%v err=%v", media, err)
	}
	if provider.id != a.ResourceID() || a.State() != Ended {
		t.Fatalf("cleanup: removed=%q state=%s", provider.id, a.State())
	}
}

func allocatedActivation(t *testing.T) *Activation {
	t.Helper()
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "assistant", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, fresh, err := s.Reserve(scope.Owner, req)
	if err != nil || !fresh {
		t.Fatalf("reserve: fresh=%t err=%v", fresh, err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	allocated(t, a)
	return a
}

// allocated creates the resource, because an attach begins only for one that was seen.
func allocated(t *testing.T, a *Activation) {
	t.Helper()
	if err := a.AllocateResource(t.Context(), &allocationInventory{}, func(context.Context, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
}
