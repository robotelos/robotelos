// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// createRefusal is a provider error that states whether the create request
// left no resource behind.
type createRefusal struct{ definite bool }

func (createRefusal) Error() string      { return "provider refused create" }
func (r createRefusal) NotCreated() bool { return r.definite }

type logBuffer struct {
	mu   sync.Mutex
	text strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

func announcedForAllocation(t *testing.T) (*Session, Request, *Activation, *logBuffer) {
	t.Helper()
	s, req, a := reserveForAllocation(t)
	logs := &logBuffer{}
	s.log = slog.New(slog.NewTextHandler(logs, nil))
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	return s, req, a, logs
}

func TestDefiniteCreateFailureReleasesTheReservationWithoutDeleting(t *testing.T) {
	s, req, a, logs := announcedForAllocation(t)
	inventory := &allocationInventory{}
	refusal := createRefusal{definite: true}
	err := a.AllocateResource(t.Context(), inventory, func(context.Context, string) error {
		return fmt.Errorf("asterisk: %w", refusal)
	})
	if !errors.Is(err, refusal) || errors.Is(err, ErrCleanupUnconfirmed) {
		t.Fatalf("definite create failure: %v", err)
	}
	if len(inventory.ids) != 0 || a.State() != Ended {
		t.Fatalf("provider calls %v, state %s", inventory.ids, a.State())
	}
	if !strings.Contains(logs.String(), a.ResourceID()) {
		t.Fatalf("definite failure log omits the resource ID:\n%s", logs)
	}
	next := req
	next.ID = "next"
	if _, fresh, err := s.Reserve(req.Scope.Owner, next); err != nil || !fresh {
		t.Fatalf("reserve after definite failure: fresh=%t err=%v", fresh, err)
	}
	if err := a.Remove(t.Context(), inventory); err != nil || len(inventory.ids) != 0 {
		t.Fatalf("repeated remove: calls=%v err=%v", inventory.ids, err)
	}
}

func TestUnknownCreateOutcomeKeepsTheReservationAndLogsTheResourceID(t *testing.T) {
	for name, createErr := range map[string]error{
		"timeout":                  context.DeadlineExceeded,
		"provider says maybe":      createRefusal{definite: false},
		"conflict-like or 5xx":     errors.New("ARI returned HTTP 409"),
		"wrapped not-definite err": fmt.Errorf("asterisk: %w", createRefusal{}),
	} {
		t.Run(name, func(t *testing.T) {
			s, req, a, logs := announcedForAllocation(t)
			inventory := &allocationInventory{}
			err := a.AllocateResource(t.Context(), inventory, func(context.Context, string) error { return createErr })
			if !errors.Is(err, createErr) || !errors.Is(err, ErrCleanupUnconfirmed) {
				t.Fatalf("unknown create outcome: %v", err)
			}
			if inventory.removes != 0 || a.State() != Closing {
				t.Fatalf("removes=%d state=%s", inventory.removes, a.State())
			}
			if !strings.Contains(logs.String(), a.ResourceID()) {
				t.Fatalf("unknown outcome log omits the resource ID:\n%s", logs)
			}
			next := req
			next.ID = "next"
			if _, _, err := s.Reserve(req.Scope.Owner, next); !errors.Is(err, ErrBusy) {
				t.Fatalf("unknown outcome released the reservation: %v", err)
			}
		})
	}
}

func TestUnknownCreateCleanupNeverDeletesAForeignResource(t *testing.T) {
	_, req, a, _ := announcedForAllocation(t)
	provider := &channelInventory{channels: map[string]bool{req.ID: true}}
	err := a.AllocateResource(t.Context(), provider, func(_ context.Context, id string) error {
		provider.channels[id] = true // the create landed, but its reply was lost
		return context.DeadlineExceeded
	})
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrCleanupUnconfirmed) {
		t.Fatalf("late resource cleanup: %v", err)
	}
	if !provider.channels[req.ID] || provider.channels[a.ResourceID()] || a.State() != Ended {
		t.Fatalf("foreign present=%t own present=%t state=%s",
			provider.channels[req.ID], provider.channels[a.ResourceID()], a.State())
	}
	for _, id := range provider.touched {
		if id != a.ResourceID() {
			t.Fatalf("provider call used %q, want %q", id, a.ResourceID())
		}
	}
}

func TestAllocationAfterRevocationIsStale(t *testing.T) {
	s, req, a, _ := announcedForAllocation(t)
	if _, err := s.Consent(req.Scope.Other, false); err != nil {
		t.Fatal(err)
	}
	inventory := &allocationInventory{}
	var calls int
	err := a.AllocateResource(t.Context(), inventory, func(context.Context, string) error {
		calls++
		return nil
	})
	if !errors.Is(err, ErrStale) || calls != 0 || len(inventory.ids) != 0 {
		t.Fatalf("revoked allocation: calls=%d provider=%v err=%v", calls, inventory.ids, err)
	}
}
