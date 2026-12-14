// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
)

// AllocateResource creates the assistant resource under the reserved ID. The
// callback must create at most one resource and honor the activation context.
// A failed create may have taken effect. Cleanup retains the reservation until
// the resource is observed and then confirmed absent.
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

	err := create(a.ctx, a.request.ID)
	s.mu.Lock()
	a.allocating = false
	a.allocated = err == nil
	a.allocationUncertain = err != nil
	if err == nil && a.canOpen() {
		s.mu.Unlock()
		return nil
	}
	a.cancel()
	s.mu.Unlock()

	if err != nil {
		err = fmt.Errorf("participation: allocate assistant: %w", err)
	} else {
		err = ErrStale
	}
	return errors.Join(err, a.Remove(cleanupCtx, inventory))
}
