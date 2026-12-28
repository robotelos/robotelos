// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participation keeps what the assistant of one phone call did in PostgreSQL (issue #533,
// docs/architecture/design-durable-participation.md). It connects the [participation.Record] of a session to the
// [participationstore.Store], and neither of them knows the other.
//
// [Own] claims a call, and one loop keeps the lease. Each audio frame is answered from memory: without a lock and without
// the database. Audio closes for good when the lease, the permission or the epoch ends. An open activation that the session
// was not told about is removed by the Call itself: one of an earlier owner, or one whose answer was lost.
//
// A [Sweeper] finds the calls whose owner stopped, claims each one as any owner does, and gives it back when the Call has removed the
// leftover. It knows only what the database knows.
//
// What this package does not do: only robotelos-participation uses it, for the sweep and the search, and no process lets an assistant in. It does not look who else is in the call before an attach, does not
// list the resources of the media server, and gives no operator a way to write an activation off (slice P3b). The
// permission is renewed by [participation.Keep] and not by the loop here.
//
// Two ways in which a call stays blocked are seen only by the caller, and P3b has to report them: an open activation of
// another generation of the call is an ErrBusy of Reserve, and an assistant that the session cannot remove is an error of
// its removal. After a restore of the database that lost an activation, only the Call that brought the assistant in knows of
// it. When its context or its process ends, or another process claims the call, a second assistant can come in, and nobody
// removes the first one but its own session, until the media server is listed (P3b). A Call that loses the call this way logs an error.
package participation

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

const (
	// requestLimit bounds a request to the store that the lease does not bound.
	requestLimit = 5 * time.Second
	// retryPause follows a failed request. After failed claims it grows up to the time between two renewals.
	retryPause = 200 * time.Millisecond
	// cleanupLimit bounds one try to remove a leftover. The next renewal starts another one.
	cleanupLimit = time.Minute
)

// Config says which call to own. Every field is needed.
type Config struct {
	Store *participationstore.Store
	Key   participationstore.Key
	// Owner names the process for an operator. Own adds a random part, so that each Call is an owner of its own.
	Owner string
	// Installation is the one of the session. Only a resource with its prefix is ever removed.
	Installation string
	// Provider names the media server that Inventory reaches.
	Provider  string
	Inventory participation.ResourceInventory
	// Renew is the time between two renewals, much shorter than the lease.
	Renew time.Duration
	// Dismissed is told that the activation of the session has to go: somebody wished it, its permission has ended, or the
	// ownership was lost. Its audio is closed already. It is told again at each renewal until the record knows that the
	// assistant is gone, so a removal that failed can be repeated. It must not block and must not call Release.
	Dismissed func(activationID string)
	Log       *slog.Logger
}

// recordStore is what a Call needs of the [participationstore.Store].
type recordStore interface {
	Claim(ctx context.Context, key participationstore.Key, owner string) (participationstore.Ownership, []participationstore.Activation, error)
	Renew(ctx context.Context, own participationstore.Ownership) (participationstore.Ownership, []participationstore.Activation, error)
	Release(ctx context.Context, own participationstore.Ownership) error
	Reserve(ctx context.Context, own participationstore.Ownership, r participationstore.Request) (participationstore.Activation, bool, error)
	Receipt(ctx context.Context, key participationstore.Key, id string) (participationstore.Activation, error)
	RenewPermission(ctx context.Context, own participationstore.Ownership, id string, permission time.Duration) (validUntil time.Time, err error)
	Begin(ctx context.Context, own participationstore.Ownership, id, op string) (participationstore.Command, error)
	Finish(ctx context.Context, own participationstore.Ownership, id, op, result string) error
	Activate(ctx context.Context, own participationstore.Ownership, id string) error
	Close(ctx context.Context, own participationstore.Ownership, id string) error
	EndUnused(ctx context.Context, own participationstore.Ownership, id string) error
	StartLook(ctx context.Context, own participationstore.Ownership, id string) (participationstore.Look, error)
	End(ctx context.Context, own participationstore.Ownership, look participationstore.Look) error
}

// Call is the ownership of one call and its [participation.Record].
type Call struct {
	config Config
	store  recordStore
	prefix string // of our own resources

	// Only the loop writes ownership. It is never nil. An ownership that was lost has expired.
	ownership atomic.Pointer[participationstore.Ownership]
	// live is the activation that may have audio: the one of the last fresh Reserve, until its end is proven.
	live atomic.Pointer[activation]
	// over: the call was given back, or another process owns it. The record refuses everything.
	over atomic.Bool

	mu        sync.Mutex
	reserving map[string]int // how many requests to reserve an ID are running
	// done is closed under mu, after which no activation becomes live.
	done chan struct{}

	turn     chan struct{} // holds one value while a round of the loop or a release is at work
	stop     context.CancelFunc
	stopped  chan struct{} // no goroutine is left
	cleaning chan struct{} // holds one value while a leftover is being removed
	cleanups sync.WaitGroup
	tidy     chan struct{} // closed once nothing is left that this Call would remove
	tidyOnce sync.Once
	foreign  string // the last activation that was reported as not ours; only the loop uses it
}

// activation is the one that the session was told about as fresh.
type activation struct {
	id         string
	epoch      int64 // of the owner that reserved it
	storeEpoch string
	// permission is its end on the local clock, with the steady reading. It is never nil, and a renewal only moves it further away.
	permission atomic.Pointer[time.Time]
	silenced   atomic.Bool
	begun      atomic.Bool // a command was sent to the store, so the assistant can be in the call
	reported   string      // the last alarm about it; only the loop uses it
}

func newActivation(id string, own participationstore.Ownership, until time.Time) *activation {
	a := &activation{id: id, epoch: own.Epoch, storeEpoch: own.StoreEpoch}
	a.permission.Store(&until)
	return a
}

// allowed answers for one frame. The first no is for good.
func (a *activation) allowed(own *participationstore.Ownership, now time.Time) bool {
	if own.Epoch != a.epoch || own.StoreEpoch != a.storeEpoch || !own.AudioAllowed(now) || expired(*a.permission.Load(), now) {
		a.silenced.Store(true)
	}
	return !a.silenced.Load()
}

// extend moves the end of the permission to until, or leaves a later one, and returns the end that counts. The answers of two
// renewals can come in any order. open is false when a frame or a close has closed the audio meanwhile, which stays so.
func (a *activation) extend(until time.Time) (end time.Time, open bool) {
	for old := a.permission.Load(); until.After(*old); old = a.permission.Load() {
		if a.permission.CompareAndSwap(old, &until) {
			break
		}
	}
	return *a.permission.Load(), !a.silenced.Load()
}

// expired reports whether end has passed on the steady clock or on the wall clock. A suspended machine can stop the first.
func expired(end, now time.Time) bool {
	return !now.Before(end) || !now.Round(0).Before(end.Round(0))
}

// Own claims the call and keeps it until ctx ends or Release has succeeded. It is a [participationstore.ErrOwned] while
// another Call has the call, in this process too. After an error nothing runs, and a claim whose answer was lost ends by itself.
//
// When ctx ends, the audio closes for good and nothing new comes in. A request that was running then can leave a row, which
// the next owner removes. The record still takes what a removal writes, and
// the lease runs out by itself.
func Own(ctx context.Context, c Config) (*Call, error) {
	if c.Store == nil {
		return nil, fmt.Errorf("own the call: %w: no store", participationstore.ErrInvalid)
	}
	return own(ctx, c, c.Store)
}

// ownerName makes each Call an owner of its own.
func ownerName(process string) string { return process + "/" + rand.Text() }

func own(ctx context.Context, config Config, store recordStore) (*Call, error) {
	return ownAfter(ctx, config, store, nil)
}

// ownAfter is own with a step between the claim and the start of the loop, so before any cleanup. Nobody renews the lease meanwhile.
// When the lease or ctx has ended after the step, nothing is started, and the lease runs out by itself.
func ownAfter(
	ctx context.Context, config Config, store recordStore, step func(ctx context.Context, owned participationstore.Ownership),
) (*Call, error) {
	prefix, err := participation.ResourcePrefix(config.Installation)
	if err != nil {
		return nil, fmt.Errorf("own the call: %w", err)
	}
	if config.Owner == "" || config.Provider == "" || config.Inventory == nil || config.Renew <= 0 || config.Dismissed == nil || config.Log == nil {
		return nil, fmt.Errorf("own the call: %w: a field of the configuration is missing", participationstore.ErrInvalid)
	}
	config.Owner = ownerName(config.Owner)
	first, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	owned, open, err := store.Claim(first, config.Key, config.Owner)
	if err != nil {
		return nil, fmt.Errorf("own the call: %w", err)
	}
	if step != nil {
		step(ctx, owned)
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("own the call: %w", err)
		}
		if owned.Expired(time.Now()) {
			return nil, fmt.Errorf("own the call: %w: the lease ended before the start", participationstore.ErrLost)
		}
	}
	life, stop := context.WithCancel(ctx)
	c := &Call{
		config: config, store: store, prefix: prefix, reserving: map[string]int{},
		done: make(chan struct{}), turn: make(chan struct{}, 1), stop: stop, stopped: make(chan struct{}), cleaning: make(chan struct{}, 1),
		tidy: make(chan struct{}),
	}
	c.ownership.Store(&owned)
	c.turn <- struct{}{}
	go c.keep(life, open)
	return c, nil
}

// Done is closed when this process does not keep the call any more: another process owns it, it was given back, or the
// context of Own has ended.
func (c *Call) Done() <-chan struct{} { return c.done }

// Release gives the call back and returns when no goroutine of it is left. While an activation has not ended, it is a
// [participation.ErrBusy], also when the database has lost the live one: only this Call still knows of its assistant. After an error the call is kept as before, and Release can be repeated.
func (c *Call) Release(ctx context.Context) error {
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("release the call: %w", ctx.Err())
	}
	// No renewal and no claim runs beside it: a claim would take the call back.
	err := c.release(ctx)
	<-c.turn
	if err != nil {
		return recordError("release the call", err)
	}
	<-c.stopped
	return nil
}

func (c *Call) release(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	if a := c.live.Load(); a != nil && !c.over.Load() {
		_, err := c.store.Receipt(ctx, c.config.Key, a.id)
		if errors.Is(err, participationstore.ErrNotFound) {
			return fmt.Errorf("%w: the database does not know the activation, and nobody has proven that it is gone", participationstore.ErrBusy)
		}
		if err != nil {
			return err //nolint:wrapcheck // Release names the operation
		}
	}
	if err := c.store.Release(ctx, *c.ownership.Load()); err != nil {
		return err //nolint:wrapcheck // Release names the operation
	}
	c.over.Store(true)
	c.stop()
	return nil
}

// keep is the loop of the call. It starts with the turn.
func (c *Call) keep(ctx context.Context, open []participationstore.Activation) {
	defer close(c.stopped)
	defer c.cleanups.Wait()
	defer c.stop()
	defer c.finish()
	c.tend(ctx, nil, open)
	pause := c.config.Renew
	retry := retryPause
	for {
		<-c.turn
		if c.over.Load() || !sleep(ctx, pause) {
			return
		}
		select {
		case c.turn <- struct{}{}:
		case <-ctx.Done():
			return
		}
		if ctx.Err() != nil { // a release can have succeeded just before
			<-c.turn
			return
		}
		var owned bool
		if pause, owned = c.renew(ctx); owned {
			continue
		}
		c.lose()
		if c.claim(ctx) {
			pause, retry = c.config.Renew, retryPause
		} else {
			pause, retry = retry, min(2*retry, max(retryPause, c.config.Renew))
		}
	}
}

// sleep reports false when ctx has ended.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// finish closes the audio. No activation becomes live after it.
func (c *Call) finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a := c.live.Load(); a != nil {
		a.silenced.Store(true)
	}
	close(c.done)
}

// renew returns the pause until the next round, or false when the loop has to claim the call again: the lease has ended or
// was lost, or nothing is left to clean up after a restore of the database.
func (c *Call) renew(ctx context.Context) (pause time.Duration, owned bool) {
	before, live := *c.ownership.Load(), c.live.Load()
	if before.Expired(time.Now()) {
		return 0, false
	}
	limited, cancel := context.WithDeadline(ctx, before.ValidUntil)
	defer cancel()
	next, open, err := c.store.Renew(limited, before)
	if err != nil {
		c.config.Log.Warn("participation: the lease of a call was not renewed", "call", c.config.Key.Call, "error", err)
		if errors.Is(err, participationstore.ErrLost) {
			return 0, false
		}
		return min(retryPause, max(0, time.Until(before.ValidUntil))), true
	}
	c.ownership.Store(&next)
	if next.CleanupOnly && len(open) == 0 {
		return 0, false // only a claim brings the call into the present life of the database
	}
	c.tend(ctx, live, open)
	return c.config.Renew, true
}

// lose closes the audio until a claim gives a new ownership, and for the live activation for good.
func (c *Call) lose() {
	lost := *c.ownership.Load()
	lost.ValidUntil = time.Time{}
	c.ownership.Store(&lost)
	if a := c.live.Load(); a != nil {
		a.silenced.Store(true)
		c.config.Dismissed(a.id)
	}
}

// claim takes the call again. It reports false when there was no good answer.
func (c *Call) claim(ctx context.Context) bool {
	limited, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	next, open, err := c.store.Claim(limited, c.config.Key, c.config.Owner)
	if err != nil {
		if errors.Is(err, participationstore.ErrOwned) {
			c.over.Store(true)
			if a := c.live.Load(); a != nil {
				const consequence = "another process has the call and can bring in a second assistant"
				if err := c.reportLost(ctx, a, requestLimit, consequence); err != nil { // nobody asks again
					c.config.Log.Error("participation: another process has the call, and it is not known whether it can find our assistant",
						"call", c.config.Key.Call, "activation", a.id, "error", err)
				}
			}
		}
		c.config.Log.Warn("participation: a call was not claimed again", "call", c.config.Key.Call, "error", err)
		return false
	}
	c.ownership.Store(&next)
	c.tend(ctx, nil, open)
	return true
}

// tend compares the open activations with the live one, and removes what nobody else removes. live is the one from before
// the list was read: when the list does not hold it, the database has lost it or it has just ended.
func (c *Call) tend(ctx context.Context, live *activation, open []participationstore.Activation) {
	leftover := false
	for _, a := range open {
		c.mu.Lock()
		current, reserving := c.live.Load(), c.reserving[a.ID] > 0
		c.mu.Unlock()
		switch {
		case current != nil && current.id == a.ID:
			live = nil
			c.tendLive(ctx, current, a)
		case a.State == participationstore.StateWrittenOff || reserving:
		default:
			if c.isOurs(a) {
				leftover = true
				c.cleanUp(ctx, a)
			}
		}
	}
	if !leftover {
		c.nothingLeft()
	}
	if live != nil && live == c.live.Load() {
		live.silenced.Store(true)
		c.config.Dismissed(live.id)
		// A short limit, because the next renewal waits for it. After an error that renewal asks again.
		_ = c.reportLost(ctx, live, retryPause, "the call stays blocked while this process keeps it")
	}
}

// reportLost raises the alarm, once for each consequence, when the database does not know the live activation. One that has ended is known.
// An error means that the database gave no answer.
func (c *Call) reportLost(ctx context.Context, live *activation, limit time.Duration, consequence string) error {
	if live.reported == consequence {
		return nil
	}
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	_, err := c.store.Receipt(limited, c.config.Key, live.id)
	if !errors.Is(err, participationstore.ErrNotFound) {
		return err //nolint:wrapcheck // only for the log
	}
	live.reported = consequence
	c.config.Log.Error("participation: the database has lost an open activation; "+consequence,
		"call", c.config.Key.Call, "activation", live.id)
	return nil
}

// tendLive closes the live activation when it is not wanted or not allowed any more. The store may not know that yet: a
// claim under the same name closes nothing while the lease in the database runs.
func (c *Call) tendLive(ctx context.Context, live *activation, a participationstore.Activation) {
	own := c.ownership.Load()
	open := a.State == participationstore.StateReserved || a.State == participationstore.StateActive
	if !open || a.Wanted != participationstore.Present {
		live.silenced.Store(true)
	}
	if live.allowed(own, time.Now()) {
		return
	}
	c.config.Dismissed(live.id) // before the database, which can take its time
	if open {
		limited, cancel := context.WithDeadline(ctx, own.ValidUntil)
		defer cancel()
		if err := c.store.Close(limited, *own, a.ID); err != nil { // repeated at the next renewal
			c.config.Log.Warn("participation: an activation was not closed", "activation", a.ID, "error", err)
		}
	}
}

// nothingLeft says that this Call has nothing more to remove. It only wakes a sweep that waits for it: Release decides.
func (c *Call) nothingLeft() { c.tidyOnce.Do(func() { close(c.tidy) }) }

// isOurs reports whether this Call may remove a leftover. One that it may not is logged once.
func (c *Call) isOurs(a participationstore.Activation) bool {
	if a.Provider == c.config.Provider && strings.HasPrefix(a.Resource, c.prefix) {
		return true
	}
	if c.foreign != a.ID {
		c.foreign = a.ID
		c.config.Log.Error("participation: an open activation is not of this installation and media server; the call stays blocked",
			"call", c.config.Key.Call, "activation", a.ID)
	}
	return false
}

// cleanUp removes a leftover beside the loop, one at a time. When that fails, the next renewal finds it again.
func (c *Call) cleanUp(ctx context.Context, a participationstore.Activation) {
	select {
	case c.cleaning <- struct{}{}:
	default:
		return
	}
	c.cleanups.Go(func() {
		defer func() { <-c.cleaning }()
		ctx, cancel := context.WithTimeout(ctx, cleanupLimit)
		defer cancel()
		if err := participation.RemoveResource(ctx, c, a.ID, a.Resource, c.config.Inventory); err != nil {
			c.config.Log.Warn("participation: a leftover was not removed", "activation", a.ID, "resource", a.Resource, "error", err)
			return
		}
		c.nothingLeft()
	})
}
