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

// Remove stops the audio and asks the provider to delete the resource at once,
// without waiting for the record. It returns nil when the record has confirmed
// the absence, which can take the time of one command and the settle time. An
// activation for which no command was begun ends at once and asks the provider
// nothing. It touches only ResourceID, never the caller-chosen activation ID.
//
// ctx bounds all of it. It is owned by the caller, so a revoked media lease
// cannot prevent the cleanup. ErrCleanupUnconfirmed means that the reservation
// stays and that a later Remove goes on. ErrBusy means that another method is at
// work. It has been canceled; AllocateResource and AttachMedia then remove the
// resource themselves.
func (a *Activation) Remove(ctx context.Context, inventory ResourceInventory) error {
	s := a.session
	s.mu.Lock()
	if s.current != a {
		s.mu.Unlock()
		return nil
	}
	a.cancel()
	if a.busy {
		s.mu.Unlock()
		return ErrBusy
	}
	a.busy = true
	ask := a.atProvider
	s.mu.Unlock()

	err := a.remove(ctx, inventory, ask)
	s.mu.Lock()
	defer s.mu.Unlock()
	a.busy = false
	if err == nil {
		a.end()
	}
	return err
}

// remove returns nil when the resource is proven gone. ask says whether the provider may have it.
func (a *Activation) remove(ctx context.Context, inventory ResourceInventory, ask bool) error {
	record, id := a.session.record, a.request.ID
	remove := func(ctx context.Context) error { return inventory.Remove(ctx, a.resourceID) }
	var removeErr error
	if ask {
		removeErr = limited(ctx, remove)
	}
	if err := limited(ctx, func(ctx context.Context) error { return record.Close(ctx, id) }); err != nil {
		return cleanupUnknown(removeErr, err)
	}
	for pause := 100 * time.Millisecond; ; {
		err := a.confirmGone(ctx, inventory)
		if err == nil {
			return nil
		}
		var wait time.Duration
		if settling, ok := errors.AsType[*SettlingError](err); ok {
			wait = max(settling.Wait, time.Millisecond) // a wait of zero must not become a busy loop
			// After a failed request the assistant may still be in the call.
			if removeErr != nil {
				removeErr = limited(ctx, remove)
			}
			if removeErr != nil {
				wait, pause = min(wait, pause), min(2*pause, time.Second)
			}
		} else if errors.Is(err, ErrPresent) {
			removeErr = limited(ctx, remove)
			wait, pause = pause, min(2*pause, time.Second)
		} else {
			return cleanupUnknown(removeErr, err)
		}
		select {
		case <-ctx.Done():
			return cleanupUnknown(removeErr, ctx.Err())
		case <-time.After(wait):
		}
	}
}

// confirmGone has the time for the record and for the provider.
func (a *Activation) confirmGone(ctx context.Context, inventory ResourceInventory) error {
	ctx, cancel := context.WithTimeout(ctx, 2*requestLimit)
	defer cancel()
	return a.session.record.ConfirmGone(ctx, a.request.ID, func(ctx context.Context) (present bool, err error) {
		err = limited(ctx, func(ctx context.Context) error {
			present, err = inventory.Exists(ctx, a.resourceID)
			return err
		})
		return present, err
	})
}

func cleanupUnknown(remove, confirm error) error {
	if remove == nil {
		return fmt.Errorf("%w: confirm the absence: %w", ErrCleanupUnconfirmed, confirm)
	}
	return fmt.Errorf("%w: remove: %w; confirm the absence: %w", ErrCleanupUnconfirmed, remove, confirm)
}
