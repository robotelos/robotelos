// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// BridgeAttachment joins a pre-created assistant resource to an established call.
// The resource and bridge identifiers come from the trusted call controller.
type BridgeAttachment interface {
	ResourceInventory
	Attach(context.Context, string, string) error
	// Members returns the resource names of everybody in the bridge, people too. The answer is complete, or there is an error.
	Members(ctx context.Context, bridge string) ([]string, error)
}

// ErrOtherAssistant says that another assistant is in the call, so this one does not take part.
var ErrOtherAssistant = errors.New("participation: another assistant is in the call")

var errNotInCall = errors.New("participation: the assistant is not in the call after its attach")

// AttachMedia attaches the allocated resource after its announcement and opens
// the audio. The returned context ends with the permission, on a consent change or on
// human hang-up.
//
// It looks at who is in the call directly before the attach and directly after it, because the record can have lost an
// assistant that is still there. It attaches only when no other assistant is in the call, and opens the audio only when its
// own one is there and no other is. Another one is an [ErrOtherAssistant], and it is never removed. Two that come at the same
// moment see each other after the attach, and both leave. No answer counts as a no.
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

	err := a.attach(bridge, provider)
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

// attach brings the resource into the call, with a look before and after it. The activation is busy.
func (a *Activation) attach(bridge string, provider BridgeAttachment) error {
	if _, err := a.look(bridge, provider); err != nil {
		return fmt.Errorf("look before the attach: %w", err)
	}
	if err := a.command(Attach, func(ctx context.Context, id string) error { return provider.Attach(ctx, bridge, id) }); err != nil {
		return err
	}
	inCall, err := a.look(bridge, provider)
	if err == nil && !inCall {
		err = errNotInCall
	}
	if err != nil {
		return fmt.Errorf("look after the attach: %w", err)
	}
	return nil
}

// look asks who is in the call, and says whether the own resource is. Another assistant is an error, also one of another
// installation: not to join is the safe side.
func (a *Activation) look(bridge string, provider BridgeAttachment) (inCall bool, err error) {
	var members []string
	err = limited(a.ctx, func(ctx context.Context) (err error) {
		if members, err = provider.Members(ctx, bridge); err != nil {
			return err
		}
		return ctx.Err() // an answer that came too late is old
	})
	if a.ctx.Err() != nil {
		return false, ErrStale
	}
	if err != nil {
		return false, err
	}
	for _, name := range members {
		if strings.HasPrefix(name, assistantPrefix) && name != a.resourceID {
			return false, fmt.Errorf("%w: %s", ErrOtherAssistant, name)
		}
	}
	return slices.Contains(members, a.resourceID), nil
}
