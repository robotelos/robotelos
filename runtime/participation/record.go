// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

var _ participation.Record = (*Call)(nil)

// outcomes are the results of a command in the words of the store.
var outcomes = map[participation.Outcome]string{
	participation.Present:        participationstore.Present,
	participation.NothingCreated: participationstore.NothingCreated,
	participation.Unclear:        participationstore.Unclear,
}

// sendNothing are the errors of the store that refuse a step. Every other one is of the database or of the context.
var sendNothing = []error{
	participationstore.ErrNotFound, participationstore.ErrOwned, participationstore.ErrLost,
	participationstore.ErrConflict, participationstore.ErrOldStore, participationstore.ErrRefused, participationstore.ErrUnclear,
	participationstore.ErrLate,
}

// recordError turns an error of the store into one of a [participation.Record].
func recordError(what string, err error) error {
	if settling, ok := errors.AsType[*participationstore.SettlingError](err); ok {
		return &participation.SettlingError{Wait: settling.Wait}
	}
	if errors.Is(err, participationstore.ErrBusy) {
		return fmt.Errorf("%s: %w: %w", what, participation.ErrBusy, err)
	}
	if errors.Is(err, participationstore.ErrInvalid) { // a mistake of the caller, which says nothing about the activation
		return fmt.Errorf("%s: %w: %w", what, participation.ErrDenied, err)
	}
	if slices.ContainsFunc(sendNothing, func(kind error) bool { return errors.Is(err, kind) }) {
		return fmt.Errorf("%s: %w: %w", what, participation.ErrRefused, err)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// owner returns the ownership for one request to the store, which compares it with the call.
func (c *Call) owner() (participationstore.Ownership, error) {
	if c.over.Load() {
		return participationstore.Ownership{}, fmt.Errorf("%w: this process does not own the call any more", participation.ErrRefused)
	}
	return *c.ownership.Load(), nil
}

// write runs one step in the store.
func (c *Call) write(what string, step func(own participationstore.Ownership) error) error {
	own, err := c.owner()
	if err != nil {
		return err
	}
	if err := step(own); err != nil {
		return recordError(what, err)
	}
	return nil
}

// Reserve implements [participation.Record]. The account and the call of the scope have to be those of this Call.
func (c *Call) Reserve(ctx context.Context, e participation.Entry) (participation.Stored, error) {
	if e.Scope.Owner.Tenant != c.config.Key.Account || e.Scope.Call != c.config.Key.Call || e.ConsentRevision > math.MaxInt64 ||
		!strings.HasPrefix(e.ResourceID, c.prefix) {
		return participation.Stored{}, fmt.Errorf("%w: the request does not fit this call", participation.ErrDenied)
	}
	own, err := c.owner()
	if err != nil {
		return participation.Stored{}, err
	}
	c.mu.Lock()
	if err := c.kept(); err != nil {
		c.mu.Unlock()
		return participation.Stored{}, err
	}
	c.reserving[e.ID]++
	c.mu.Unlock()
	stored, fresh, err := c.store.Reserve(ctx, own, storeRequest(e, c.config.Provider))
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reserving[e.ID]--
	if c.reserving[e.ID] == 0 {
		delete(c.reserving, e.ID)
	}
	if errors.Is(err, participationstore.ErrConflict) {
		return participation.Stored{}, fmt.Errorf("reserve: %w: %w", participation.ErrConflict, err)
	}
	if err != nil {
		return participation.Stored{}, recordError("reserve", err)
	}
	if fresh {
		if err := c.goLive(newActivation(e.ID, own, stored.ValidUntil)); err != nil {
			return participation.Stored{}, err // what was stored is a leftover now
		}
	}
	state := participation.State(stored.State)
	if stored.State == participationstore.StateWrittenOff {
		state = participation.Closing // it is not proven gone
	}
	return participation.Stored{Fresh: fresh, ResourceID: stored.Resource, State: state, PermissionUntil: stored.ValidUntil}, nil
}

// storeRequest is what the store keeps for the entry. It is the only place that builds a request of the store.
func storeRequest(e participation.Entry, provider string) participationstore.Request {
	return participationstore.Request{
		ID: e.ID, Principal: e.Scope.Owner.Principal, Agent: e.Scope.Agent, Audience: e.Scope.Audience, Grant: e.Grant,
		Other: otherOf(e.Scope.Other), ConsentRevision: int64(e.ConsentRevision), Permission: e.Permission, Provider: provider,
		Resource: e.ResourceID,
	}
}

// otherOf is the other person as the store keeps it. The length keeps the end of the tenant from being read as the start of
// the principal.
func otherOf(s participation.Subject) string {
	return fmt.Sprintf("%d:%s:%s", len(s.Tenant), s.Tenant, s.Principal)
}

// kept is an error when the loop has ended. It requires mu.
func (c *Call) kept() error {
	select {
	case <-c.done:
		return fmt.Errorf("%w: nobody keeps the call any more", participation.ErrRefused)
	default:
		return nil
	}
}

// goLive makes a fresh activation the live one. It requires mu.
func (c *Call) goLive(a *activation) error {
	if err := c.kept(); err != nil {
		return err
	}
	if own := c.ownership.Load(); own.Epoch != a.epoch || own.StoreEpoch != a.storeEpoch {
		return fmt.Errorf("%w: the ownership has changed meanwhile", participation.ErrRefused)
	}
	if c.live.Load() != nil { // the database does not know it any more, and nobody has proven that it is gone
		return fmt.Errorf("%w: the last assistant is not proven gone", participation.ErrBusy)
	}
	c.live.Store(a)
	return nil
}

// RenewPermission implements [participation.Record]. The database can know a longer permission than this Call, after a lost
// answer, and it knows nothing of audio that this Call has closed. So the Call itself checks that the audio may still be open,
// before the request and after it, and the request ends with the permission. A no of the store closes the audio at once: the loop
// would see the reason only when it renews the lease.
func (c *Call) RenewPermission(ctx context.Context, id string, permission time.Duration) (time.Time, error) {
	refused := fmt.Errorf("renew the permission: %w: it has ended, or the activation may not take part", participation.ErrRefused)
	a := c.live.Load()
	if a == nil || a.id != id || !a.allowed(c.ownership.Load(), time.Now()) {
		return time.Time{}, refused
	}
	limited, cancel := context.WithDeadline(ctx, *a.permission.Load())
	defer cancel()
	var until time.Time
	err := c.write("renew the permission", func(own participationstore.Ownership) (err error) {
		until, err = c.store.RenewPermission(limited, own, id, permission)
		return err //nolint:wrapcheck // write names the operation
	})
	if errors.Is(err, participation.ErrRefused) {
		a.silenced.Store(true)
		return time.Time{}, err
	}
	// The old end is still stored here, or the one of another renewal that was faster. An answer after it opens nothing.
	if a.allowed(c.ownership.Load(), time.Now()) {
		if err != nil {
			return time.Time{}, err
		}
		if end, open := a.extend(until); open {
			return end, nil
		}
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %w", refused, err)
	}
	return time.Time{}, refused
}

// comesIn runs a step that brings the assistant closer. Only the live activation may take it, and only while it was never
// silenced: the store may not know yet that the activation has to go.
func (c *Call) comesIn(what, id string, step func(own participationstore.Ownership) error) error {
	a := c.live.Load()
	if a == nil || a.id != id || a.silenced.Load() {
		return fmt.Errorf("%s: %w: the activation may not come in", what, participation.ErrRefused)
	}
	a.begun.Store(true)
	return c.write(what, step)
}

// Begin implements [participation.Record].
func (c *Call) Begin(ctx context.Context, id string, op participation.Operation) (participation.Permit, error) {
	var command participationstore.Command
	err := c.comesIn("begin a command", id, func(own participationstore.Ownership) (err error) {
		command, err = c.store.Begin(ctx, own, id, string(op))
		return err //nolint:wrapcheck // write names the operation
	})
	if err != nil {
		return participation.Permit{}, err
	}
	return participation.Permit{SendBefore: command.SendBefore, Expired: command.Expired}, nil
}

// Finish implements [participation.Record].
func (c *Call) Finish(ctx context.Context, id string, op participation.Operation, outcome participation.Outcome) error {
	return c.write("finish a command", func(own participationstore.Ownership) error {
		return c.store.Finish(ctx, own, id, string(op), outcomes[outcome])
	})
}

// Activate implements [participation.Record].
func (c *Call) Activate(ctx context.Context, id string) error {
	return c.comesIn("activate", id, func(own participationstore.Ownership) error { return c.store.Activate(ctx, own, id) })
}

// Close implements [participation.Record]. The audio is closed before the database is asked, and also when it fails.
func (c *Call) Close(ctx context.Context, id string) error {
	if a := c.live.Load(); a != nil && a.id == id {
		a.silenced.Store(true)
	}
	return c.write("close", func(own participationstore.Ownership) error { return c.store.Close(ctx, own, id) })
}

// ConfirmGone implements [participation.Record].
func (c *Call) ConfirmGone(ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
	return c.write("confirm the absence", func(own participationstore.Ownership) error {
		err := c.proveGone(ctx, own, id, exists)
		if err == nil {
			c.mu.Lock()
			defer c.mu.Unlock()
			if a := c.live.Load(); a != nil && a.id == id {
				c.live.Store(nil)
			}
			return nil
		}
		if now := c.ownership.Load(); (errors.Is(err, participationstore.ErrLost) || errors.Is(err, participationstore.ErrRefused)) &&
			(now.Epoch != own.Epoch || now.StoreEpoch != own.StoreEpoch) {
			// This call was claimed again meanwhile. The caller asks again, with the new epoch.
			return &participationstore.SettlingError{Wait: time.Millisecond}
		}
		return err
	})
}

// proveGone returns nil when the activation has ended. No transaction is open while the provider is asked.
func (c *Call) proveGone(
	ctx context.Context, own participationstore.Ownership, id string, exists func(context.Context) (bool, error),
) error {
	a, err := c.store.Receipt(ctx, c.config.Key, id)
	if err != nil {
		return err //nolint:wrapcheck // write names the operation
	}
	if a.State == participationstore.StateEnded {
		return nil
	}
	if a.State != participationstore.StateClosing { // a closing one never goes back
		return fmt.Errorf("%w: the activation is %s", participationstore.ErrRefused, a.State)
	}
	// This Call remembers a command that the row does not show: the database can have lost the row, and the same ID was reserved again.
	if live := c.live.Load(); live == nil || live.id != id || !live.begun.Load() {
		err = c.store.EndUnused(ctx, own, id)
		// After a restore the row does not prove that no command was begun. Then only a look decides too.
		if !errors.Is(err, participationstore.ErrSettling) && !errors.Is(err, participationstore.ErrOldStore) {
			return err //nolint:wrapcheck // write names the operation
		}
	}
	look, err := c.store.StartLook(ctx, own, id)
	if err != nil {
		return err //nolint:wrapcheck // write names the operation
	}
	present, err := exists(ctx)
	if err != nil {
		return fmt.Errorf("look for the resource: %w", err)
	}
	if present {
		return participation.ErrPresent
	}
	return c.store.End(ctx, own, look) //nolint:wrapcheck // write names the operation
}

// AudioAllowed implements [participation.Record]. It reads memory only.
func (c *Call) AudioAllowed(now time.Time) bool {
	a := c.live.Load()
	return a != nil && a.allowed(c.ownership.Load(), now)
}
