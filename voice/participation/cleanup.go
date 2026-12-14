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
// provider observes the resource as absent. The caller must settle outstanding
// allocation before invoking Remove. It touches only ResourceID, the same ID
// used for allocation, never the caller-chosen activation ID.
// Cleanup uses a caller-owned context so a revoked media lease cannot prevent it.
func (a *Activation) Remove(ctx context.Context, inventory ResourceInventory) error {
	s := a.session
	s.mu.Lock()
	current := s.current == a
	if current {
		a.cancel()
	}
	s.mu.Unlock()
	if !current {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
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
