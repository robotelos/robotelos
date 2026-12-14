// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrCleanupUnconfirmed = errors.New("participation: assistant resource state is unknown")

// ResourceInventory is the cleanup surface for an idempotent provider delete
// and observation of one stable assistant resource.
type ResourceInventory interface {
	Remove(context.Context, string) error
	Exists(context.Context, string) (bool, error)
}

// Remove stops audio, requests deletion and keeps the reservation until the
// provider observes the resource as absent. An unknown allocation must be
// observed before deletion because an earlier negative lookup can predate it.
// A caller that allocates independently must settle that operation first.
// It touches only ResourceID, the same ID used for allocation, never the
// caller-chosen activation ID.
// Cleanup uses a caller-owned context so a revoked media lease cannot prevent it.
func (a *Activation) Remove(ctx context.Context, inventory ResourceInventory) error {
	s := a.session
	s.mu.Lock()
	if s.current != a {
		s.mu.Unlock()
		return nil
	}
	a.cancel()
	if a.allocating || a.attaching || a.removing {
		s.mu.Unlock()
		return ErrBusy
	}
	if a.notCreated {
		// The provider proved that the only create left no resource, so
		// there is nothing to delete or observe.
		a.state = Ended
		s.current = nil
		s.mu.Unlock()
		return nil
	}
	a.removing = true
	uncertain := a.allocationUncertain
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		a.removing = false
		s.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if uncertain {
		exists, err := inventory.Exists(ctx, a.resourceID)
		if err != nil {
			return cleanupUnknown(nil, err)
		}
		if !exists {
			return fmt.Errorf("%w: allocation has not been observed", ErrCleanupUnconfirmed)
		}
		s.mu.Lock()
		a.allocationUncertain = false
		s.mu.Unlock()
	}
	removeErr := inventory.Remove(ctx, a.resourceID)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		exists, err := inventory.Exists(ctx, a.resourceID)
		if err != nil {
			return cleanupUnknown(removeErr, err)
		}
		if !exists {
			a.confirmRemoved()
			return nil
		}
		select {
		case <-ctx.Done():
			return cleanupUnknown(removeErr, ctx.Err())
		case <-ticker.C:
		}
	}
}

func cleanupUnknown(remove, observe error) error {
	if remove == nil {
		return fmt.Errorf("%w: observe removal: %w", ErrCleanupUnconfirmed, observe)
	}
	return fmt.Errorf("%w: remove: %w; observe: %w", ErrCleanupUnconfirmed, remove, observe)
}
