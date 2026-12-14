// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
)

// BridgeAttachment joins a pre-created assistant resource to an established call.
// The resource and bridge identifiers come from the trusted call controller.
type BridgeAttachment interface {
	ResourceInventory
	Attach(context.Context, string, string) error
}

// AttachMedia attaches the reserved resource after its announcement. A failed
// attach can have taken effect, so close the media lease and compensate by
// removing the stable resource. The caller must settle its creation first.
// cleanupCtx must remain available when the activation's lease is revoked.
func (a *Activation) AttachMedia(cleanupCtx context.Context, bridge string, provider BridgeAttachment) (context.Context, error) {
	s := a.session
	s.mu.Lock()
	if !a.canOpen() {
		s.mu.Unlock()
		return nil, ErrStale
	}
	if !a.announced {
		s.mu.Unlock()
		return nil, ErrDenied
	}
	if a.allocating || a.attaching {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	a.attaching = true
	s.mu.Unlock()

	err := provider.Attach(a.ctx, bridge, a.resourceID)
	s.mu.Lock()
	a.attaching = false
	if err != nil {
		err = fmt.Errorf("participation: attach assistant: %w", err)
	} else {
		var mediaCtx context.Context
		mediaCtx, err = a.openMediaLocked()
		if err == nil {
			s.mu.Unlock()
			return mediaCtx, nil
		}
	}
	a.cancel()
	s.mu.Unlock()
	return nil, errors.Join(err, a.Remove(cleanupCtx, provider))
}
