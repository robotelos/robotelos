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
// removal, Remove repeats it. ctx is owned by the caller, so a revoked
// permission cannot prevent the cleanup. ErrCleanupUnconfirmed means that the
// reservation stays and that a later Remove goes on. ErrBusy means that another
// method is at work. It has been canceled. AllocateResource and AttachMedia then
// remove the resource themselves; after Reserve the caller calls Remove again. For an
// activation that [Keep] keeps, the caller does not call Remove: Keep does,
// and AllocateResource and AttachMedia do when they fail.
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

func (a *Activation) remove(ctx context.Context, inventory ResourceInventory, ask bool) error {
	r := removal{record: a.session.record, id: a.request.ID, resourceID: a.resourceID, inventory: inventory}
	return r.run(ctx, ask)
}

// RemoveResource removes the assistant of an activation that no [Session] knows, and returns nil when the record has
// confirmed the absence. It works like [Activation.Remove], and it always asks the provider to remove. id names the
// activation and resourceID its resource, as the record stored it: the caller has to make sure that the resource is its
// own. ctx bounds all of it and needs a deadline. A removal of the same resource beside it is harmless.
func RemoveResource(ctx context.Context, record Record, id, resourceID string, inventory ResourceInventory) error {
	r := removal{record: record, id: id, resourceID: resourceID, inventory: inventory}
	return r.run(ctx, true)
}

// removal takes one resource out.
type removal struct {
	record         Record
	id, resourceID string
	inventory      ResourceInventory
	closed         bool // the record knows that the assistant has to go
}

// run returns nil when the resource is proven gone. ask says whether the provider may have it. It goes on until the
// provider has taken a removal, whatever the record answers: the assistant may still be in the call.
func (r *removal) run(ctx context.Context, ask bool) error {
	remove := func() error {
		return limited(ctx, func(ctx context.Context) error { return r.inventory.Remove(ctx, r.resourceID) })
	}
	var removeErr error
	if ask {
		removeErr = remove()
	}
	for pause := 100 * time.Millisecond; ; pause = min(2*pause, time.Second) {
		err := r.proveGone(ctx)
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
func (r *removal) proveGone(ctx context.Context) error {
	if !r.closed {
		if err := limited(ctx, func(ctx context.Context) error { return r.record.Close(ctx, r.id) }); err != nil {
			return err
		}
		r.closed = true
	}
	return r.confirmGone(ctx)
}

// confirmGone has the time for the record and for the provider.
func (r *removal) confirmGone(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*requestLimit)
	defer cancel()
	return r.record.ConfirmGone(ctx, r.id, func(ctx context.Context) (present bool, err error) {
		err = limited(ctx, func(ctx context.Context) error {
			present, err = r.inventory.Exists(ctx, r.resourceID)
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
