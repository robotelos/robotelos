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

// AttachMedia attaches the allocated resource after its announcement and opens
// the audio. The returned context ends with the permission, on a consent change or on
// human hang-up.
//
// When a step of the attach fails, the activation is over: a failed attach can
// have taken effect, so AttachMedia removes the resource, as Remove does.
// cleanupCtx bounds that. It needs a deadline, and it must remain available when
// the activation's permission is revoked. When the activation was already over or busy, or nothing was announced,
// AttachMedia does nothing, and the caller still has to Remove the resource.
func (a *Activation) AttachMedia(cleanupCtx context.Context, bridge string, provider BridgeAttachment) (context.Context, error) {
	s := a.session
	s.mu.Lock()
	if err := a.mayStep(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	a.busy = true
	s.mu.Unlock()

	err := a.command(Attach, func(ctx context.Context, id string) error { return provider.Attach(ctx, bridge, id) })
	if err == nil {
		err = a.write(func(ctx context.Context) error { return s.record.Activate(ctx, a.request.ID) })
	}
	s.mu.Lock()
	a.busy = false
	var mediaCtx context.Context
	if err == nil {
		mediaCtx, err = a.openMedia()
	}
	if err == nil {
		s.mu.Unlock()
		return mediaCtx, nil
	}
	a.cancel()
	s.mu.Unlock()
	return nil, errors.Join(fmt.Errorf("participation: attach assistant: %w", err), a.Remove(cleanupCtx, provider))
}
