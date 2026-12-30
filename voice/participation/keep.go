// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// retryPause follows a renewal that had no answer, unless renewals are closer together anyway, and a try to take the assistant out
// that had no proof.
const retryPause = 500 * time.Millisecond

// KeepConfig says how to keep an assistant in the call. Every field is needed.
type KeepConfig struct {
	// Authority says whether the request is still permitted. It is asked before each renewal. [ErrDenied] is a no, which ends the
	// permission at once. After any other error it is asked again until the end of the permission. An answer that takes longer than
	// its context counts as none. One that never comes closes nothing later, but its goroutine stays until it returns. An error
	// holds no principal and no grant, because it is logged.
	Authority func(ctx context.Context, req Request) error
	// Inventory takes the assistant out.
	Inventory ResourceInventory
	// Renew is the time between two renewals, at most half of the permission given to [New], so that a lost one can be repeated.
	Renew time.Duration
	// RemoveLimit bounds one try to take the assistant out. The time of a command and the settle time have to fit into it.
	RemoveLimit time.Duration
}

// Keep renews the permission of a for as long as the authority says yes, and returns when a is not in the call any more. Call it
// right after the fresh [Session.Reserve], because what comes before the audio can take longer than one permission. It may also
// have ended already.
//
// When the permission ends for any reason, the audio is closed at once. Then Keep takes the assistant out, and repeats that until
// the record has confirmed the absence, which is nil. So for a kept activation nobody else calls [Activation.Remove]; to take it
// out, withdraw the consent, call [Activation.Stop] or end ctx. The end of ctx closes the audio too. After it Keep has one more
// RemoveLimit for the proof, and [ErrCleanupUnconfirmed] says that there was none: the assistant can still be in the call, and the
// reservation stays.
//
// With a wrong configuration, an [ErrDenied], Keep only stops the activation, and the caller has to remove it.
func Keep(ctx context.Context, a *Activation, c KeepConfig) error {
	if a == nil {
		return fmt.Errorf("%w: no activation to keep", ErrDenied)
	}
	if c.Authority == nil || c.Inventory == nil || c.Renew <= 0 || c.Renew > a.session.permission/2 || c.RemoveLimit <= 0 {
		a.Stop()
		return fmt.Errorf("%w: an authority, an inventory, a limit and a renewal after at most half of the permission are needed", ErrDenied)
	}
	release := context.AfterFunc(ctx, a.Stop)
	defer release()
	go a.renewUntilTheEnd(c) // beside the wait, so that an authority that ignores its context does not hold the removal
	<-a.ctx.Done()
	for ctx.Err() == nil {
		err := a.takeOut(ctx, c)
		if err == nil {
			return nil
		}
		a.session.log.Error("participation: the assistant is not proven gone, trying again",
			"activation", a.request.ID, "resource", a.ResourceID(), "error", err)
		select { // so that a limit too short for any removal does not spin
		case <-ctx.Done():
		case <-time.After(retryPause):
		}
	}
	return a.takeOut(context.WithoutCancel(ctx), c)
}

// renewUntilTheEnd returns when the permission has ended and no request runs any more.
func (a *Activation) renewUntilTheEnd(c KeepConfig) {
	for next := time.After(c.Renew); ; {
		select {
		case <-a.ctx.Done():
			return
		case <-next:
		}
		next = time.After(c.Renew) // from before the request
		err := a.askAndRenew(c.Authority)
		if err == nil {
			continue
		}
		a.session.log.Warn("participation: the permission was not renewed",
			"activation", a.request.ID, "ended", a.ctx.Err() != nil, "error", err)
		next = time.After(min(retryPause, c.Renew))
	}
}

// askAndRenew renews once, after a yes of the authority. A no ends the permission.
func (a *Activation) askAndRenew(authority func(context.Context, Request) error) error {
	err := limited(a.ctx, func(ctx context.Context) error {
		if err := authority(ctx, a.request); err != nil {
			return err
		}
		return ctx.Err() // a yes that came too late is old
	})
	if errors.Is(err, ErrDenied) {
		a.Stop()
	}
	if err != nil {
		return fmt.Errorf("ask the authority: %w", err)
	}
	return a.renew()
}

// renew extends the permission, which has to run before the request to the record and after it. Only a renewal after a yes of the
// authority calls it. It does not count as busy: the assistant can come in beside it.
func (a *Activation) renew() error {
	s := a.session
	s.mu.Lock()
	runs := a.mayStay()
	s.mu.Unlock()
	if !runs {
		return ErrStale
	}
	var end time.Time
	err := limited(a.ctx, func(ctx context.Context) (err error) {
		end, err = s.record.RenewPermission(ctx, a.request.ID, s.permission)
		return err
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if errors.Is(err, ErrRefused) {
		a.cancel()
	}
	switch runs = a.mayStay(); {
	case err != nil:
		return fmt.Errorf("renew the permission in the record: %w", err)
	case !runs:
		return ErrStale
	case end.After(a.until):
		a.lastsUntil(end)
	}
	return nil
}

// mayStay says whether the permission may be renewed. The first no is for good. It requires the session lock.
func (a *Activation) mayStay() bool {
	s := a.session
	if s.current != a || (a.state != Reserved && a.state != Active) || a.request.ConsentRevision != s.revision {
		a.cancel()
	}
	return a.permitted(time.Now())
}

// takeOut removes the assistant within the limit. It waits for AllocateResource and AttachMedia, which are canceled and remove by
// themselves.
func (a *Activation) takeOut(ctx context.Context, c KeepConfig) error {
	ctx, cancel := context.WithTimeout(ctx, c.RemoveLimit)
	defer cancel()
	for pause := 100 * time.Millisecond; ; pause = min(2*pause, time.Second) {
		err := a.Remove(ctx, c.Inventory)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			if !errors.Is(err, ErrCleanupUnconfirmed) {
				err = fmt.Errorf("%w: %w", ErrCleanupUnconfirmed, err)
			}
			return err
		case <-time.After(pause):
		}
	}
}
