// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
)

// notCreated is implemented by provider create errors. NotCreated reports true
// only when the provider proved that the create request left no resource.
type notCreated interface{ NotCreated() bool }

func definitelyNotCreated(err error) bool {
	var outcome notCreated
	return errors.As(err, &outcome) && outcome.NotCreated()
}

// AllocateResource creates the assistant resource under ResourceID. The
// callback must create at most one resource and honor the activation context.
// A create error that reports NotCreated releases the reservation without any
// provider call. Any other failed create may have taken effect: cleanup retains
// the reservation until the resource is observed and then confirmed absent.
func (a *Activation) AllocateResource(cleanupCtx context.Context, inventory ResourceInventory, create func(context.Context, string) error) error {
	s := a.session
	s.mu.Lock()
	switch {
	case !a.canOpen():
		s.mu.Unlock()
		return ErrStale
	case !a.announced:
		s.mu.Unlock()
		return ErrDenied
	case a.allocating || a.allocated || a.attaching:
		s.mu.Unlock()
		return ErrBusy
	}
	a.allocating = true
	s.mu.Unlock()

	err := create(a.ctx, a.resourceID)
	definite := err != nil && definitelyNotCreated(err)
	s.mu.Lock()
	a.allocating = false
	a.allocated = err == nil
	a.allocationUncertain = err != nil && !definite
	a.notCreated = definite
	if err == nil && a.canOpen() {
		s.mu.Unlock()
		return nil
	}
	a.cancel()
	s.mu.Unlock()

	switch {
	case definite:
		s.log.Info("participation: assistant resource was not created",
			"activation", a.request.ID, "resource", a.resourceID, "error", err)
		err = fmt.Errorf("participation: allocate assistant: %w", err)
	case err != nil:
		s.log.Warn("participation: assistant resource create outcome unknown",
			"activation", a.request.ID, "resource", a.resourceID, "error", err)
		err = fmt.Errorf("participation: allocate assistant: %w", err)
	default:
		err = ErrStale
	}
	return errors.Join(err, a.Remove(cleanupCtx, inventory))
}
