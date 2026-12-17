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
// ctx bounds all of it and needs a deadline: while the provider takes no
// removal, Remove repeats it. ctx is owned by the caller, so a revoked media
// lease cannot prevent the cleanup. ErrCleanupUnconfirmed means that the
// reservation stays and that a later Remove goes on. ErrBusy means that another
// method is at work. It has been canceled. AllocateResource and AttachMedia then
// remove the resource themselves; after Reserve the caller calls Remove again.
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

// remove returns nil when the resource is proven gone. ask says whether the provider may have it. It goes on until the
// provider has taken a removal, whatever the record answers: the assistant may still be in the call.
func (a *Activation) remove(ctx context.Context, inventory ResourceInventory, ask bool) error {
	remove := func() error {
		return limited(ctx, func(ctx context.Context) error { return inventory.Remove(ctx, a.resourceID) })
	}
	var removeErr error
	if ask {
		removeErr = remove()
	}
	closed := false
	for pause := 100 * time.Millisecond; ; pause = min(2*pause, time.Second) {
		err := a.proveGone(ctx, inventory, &closed)
		if err == nil {
			return nil
		}
		settling, early := errors.AsType[*SettlingError](err)
		present := errors.Is(err, ErrPresent)
		if !early && !present && removeErr == nil {
			return cleanupUnknown(nil, err)
		}
		if present || removeErr != nil {
			removeErr = remove()
		}
		wait := pause
		if early && removeErr == nil {
			wait = max(settling.Wait, time.Millisecond) // a wait of zero must not become a busy loop
		}
		select {
		case <-ctx.Done():
			return cleanupUnknown(removeErr, errors.Join(ctx.Err(), err))
		case <-time.After(wait):
		}
	}
}

// proveGone writes once that the assistant has to go, and then asks for the proof.
func (a *Activation) proveGone(ctx context.Context, inventory ResourceInventory, closed *bool) error {
	if !*closed {
		if err := limited(ctx, func(ctx context.Context) error { return a.session.record.Close(ctx, a.request.ID) }); err != nil {
			return err
		}
		*closed = true
	}
	return a.confirmGone(ctx, inventory)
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
