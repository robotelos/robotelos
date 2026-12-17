// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// notCreated is implemented by provider create errors. NotCreated reports true
// only when the provider proved that the create request left no resource.
type notCreated interface{ NotCreated() bool }

func definitelyNotCreated(err error) bool {
	var outcome notCreated
	return errors.As(err, &outcome) && outcome.NotCreated()
}

// AllocateResource creates the assistant resource under ResourceID. The
// callback must create at most one resource and honor its context, which ends
// with the activation and with the time to send the command. It is the only way
// to create the resource: the record knows of no other one, so Remove would not
// look for it.
//
// When a step of the create fails, the activation is over, and AllocateResource
// removes what the create may have left, as Remove does. cleanupCtx bounds that and
// needs a deadline.
// When the activation was already over or busy, or nothing was announced,
// AllocateResource does nothing.
func (a *Activation) AllocateResource(cleanupCtx context.Context, inventory ResourceInventory, create func(context.Context, string) error) error {
	s := a.session
	s.mu.Lock()
	err := a.mayStep()
	if err == nil && a.atProvider {
		err = ErrBusy
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	a.busy = true
	s.mu.Unlock()

	err = a.command(Create, create)
	s.mu.Lock()
	a.busy = false
	if err == nil && !a.canOpen() {
		err = ErrStale
	}
	if err == nil {
		s.mu.Unlock()
		return nil
	}
	a.cancel()
	s.mu.Unlock()
	return errors.Join(fmt.Errorf("participation: allocate assistant: %w", err), a.Remove(cleanupCtx, inventory))
}

// command writes to the record that op is on its way, sends it once and writes what it left behind. The activation is busy.
func (a *Activation) command(op Operation, send func(context.Context, string) error) error {
	s := a.session
	var permit Permit
	if err := a.write(func(ctx context.Context) (err error) {
		permit, err = s.record.Begin(ctx, a.request.ID, op)
		return err
	}); err != nil {
		return fmt.Errorf("record the begin: %w", err)
	}
	s.mu.Lock()
	sending := a.canOpen() && !permit.Expired(time.Now()) // the consent or the time may have gone meanwhile
	if sending {
		a.atProvider = true
	}
	s.mu.Unlock()

	outcome, err := NothingCreated, ErrStale
	if op == Attach {
		outcome = Present // as the create left it
	}
	if sending {
		outcome, err = a.send(op, permit.SendBefore, send)
	}
	return errors.Join(err, a.write(func(ctx context.Context) error {
		if err := s.record.Finish(ctx, a.request.ID, op, outcome); err != nil {
			return fmt.Errorf("record the result: %w", err)
		}
		return nil
	}))
}

// send sends one command, which ends at the latest with its permit.
func (a *Activation) send(op Operation, before time.Time, send func(context.Context, string) error) (Outcome, error) {
	ctx, cancel := context.WithDeadline(a.ctx, before)
	defer cancel()
	err := send(ctx, a.resourceID)
	if err == nil {
		return Present, nil
	}
	if op == Create && definitelyNotCreated(err) {
		a.session.mu.Lock()
		a.atProvider = false
		a.session.mu.Unlock()
		a.session.log.Info("participation: assistant resource was not created",
			"activation", a.request.ID, "resource", a.resourceID, "error", err)
		return NothingCreated, err
	}
	a.session.log.Warn("participation: outcome of a command unknown",
		"operation", op, "activation", a.request.ID, "resource", a.resourceID, "error", err)
	return Unclear, err
}

// write runs one step of the record for as long as the activation lasts. When the activation ends meanwhile, nobody
// waits for the step and it is not repeated: the settle time covers a result that was not written.
func (a *Activation) write(step func(context.Context) error) error {
	err := limited(a.ctx, step)
	if err != nil && a.ctx.Err() != nil {
		return ErrStale
	}
	return err
}
