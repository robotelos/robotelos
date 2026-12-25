// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/binary"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

// SweepConfig says what a [Sweeper] cleans up, and how fast. Every field is needed, and none has a default.
type SweepConfig struct {
	// Store claims the calls and writes, one account at a time. Finder reads in all accounts, with a login of its own.
	Store  *participationstore.Store
	Finder *participationstore.Finder
	// Owner names the process for an operator, in at most 101 characters. Each claim adds a random part.
	Owner string
	// Installation is the one of the sessions. Only a resource with its prefix is ever removed.
	Installation string
	// Provider names the media server that Inventory reaches.
	Provider string
	// Inventory has to return soon after its context has ended. The end of a visit, and so of Run, waits for it.
	Inventory participation.ResourceInventory
	// Renew is the time between two renewals of the lease on a call, much shorter than the lease.
	Renew time.Duration
	// Every is the time between two looks for calls. Each one is up to a tenth shorter or longer, so that processes that started
	// together do not look together.
	Every time.Duration
	// Parallel is how many calls are cleaned up at once.
	Parallel int
	// Attempt bounds one try for a call, so that a media server that hangs does not keep its place. It is longer than the longest wait
	// of the store and one request to it. The settle time is stored, so it goes on between two tries.
	Attempt time.Duration
	// RetryFirst is the pause after the first failed try of a call. It doubles with each one, up to RetryMost.
	RetryFirst, RetryMost time.Duration
	// Metrics hears the looks and the visits.
	Metrics SweepMetrics
	Log     *slog.Logger
}

func (c SweepConfig) check(longestWait time.Duration) error {
	if c.Owner == "" {
		return fmt.Errorf("%w: no owner", participationstore.ErrInvalid)
	}
	// With the rules of the store, so that a name which it refuses ends the start of the process and not each claim.
	if err := participationstore.CheckOwner(ownerName(c.Owner)); err != nil {
		return err //nolint:wrapcheck // newSweeper names the operation
	}
	if err := participationstore.CheckProvider(c.Provider); err != nil {
		return err //nolint:wrapcheck // newSweeper names the operation
	}
	for _, rule := range []struct {
		kept bool
		text string
	}{
		{c.Inventory != nil, "no inventory"},
		{c.Log != nil, "no log"},
		{c.Metrics != nil, "no metrics"},
		{c.Renew > 0 && c.Every > 0, "the times between two renewals and between two looks are more than zero"},
		{c.Parallel > 0 && c.Parallel <= participationstore.MostStranded, "the number of calls at once is 1 to 1000"},
		{c.Attempt > longestWait+requestLimit, "an attempt is longer than the longest wait of the store and one request"},
		{
			c.RetryFirst >= time.Microsecond && c.RetryFirst <= c.RetryMost && c.RetryMost <= time.Hour,
			"the first pause is at least 1µs and not longer than the longest, which is at most one hour",
		},
	} {
		if !rule.kept {
			return fmt.Errorf("%w: %s", participationstore.ErrInvalid, rule.text)
		}
	}
	return nil
}

// sweepStore is what a Sweeper needs of the [participationstore.Store].
type sweepStore interface {
	recordStore
	StartCheck(ctx context.Context, own participationstore.Ownership, first, most time.Duration) error
	Postpone(ctx context.Context, own participationstore.Ownership, first, most time.Duration) error
	LongestWait() time.Duration
}

// strandedFinder is what a Sweeper needs of the [participationstore.Finder].
type strandedFinder interface {
	Stranded(ctx context.Context, provider, prefix string, limit int) ([]participationstore.Key, error)
}

// Sweeper cleans up the calls whose owner stopped while an assistant was open. It claims such a call as any owner does, so only one
// process has it, removes the assistant by its name, and gives the call back when the absence is proven. It invites nobody.
type Sweeper struct {
	config  SweepConfig
	prefix  string // of our own resources
	store   sweepStore
	finder  strandedFinder
	random  *rand.Rand // only the loop of Run uses it
	started atomic.Bool
}

// NewSweeper returns a sweeper that does nothing before [Sweeper.Run].
func NewSweeper(c SweepConfig) (*Sweeper, error) {
	if c.Store == nil || c.Finder == nil {
		return nil, fmt.Errorf("sweep: %w: no store or no finder", participationstore.ErrInvalid)
	}
	var seed [16]byte
	_, _ = cryptorand.Read(seed[:]) // it never returns an error since Go 1.24
	random := rand.New(rand.NewPCG(binary.NativeEndian.Uint64(seed[:8]), binary.NativeEndian.Uint64(seed[8:])))
	return newSweeper(c, c.Store, c.Finder, random)
}

func newSweeper(c SweepConfig, store sweepStore, finder strandedFinder, random *rand.Rand) (*Sweeper, error) {
	prefix, err := participation.ResourcePrefix(c.Installation)
	if err != nil {
		return nil, fmt.Errorf("sweep: %w", err)
	}
	if err := c.check(store.LongestWait()); err != nil {
		return nil, fmt.Errorf("sweep: %w", err)
	}
	return &Sweeper{config: c, prefix: prefix, store: store, finder: finder, random: random}, nil
}

// Run looks for calls until ctx ends, and returns nil when no goroutine of it is left. That takes at most the time of two requests to
// the store after the end, and the time in which the Inventory returns. Run works once.
//
// A database that does not answer is logged and asked again. Without a claim nothing is removed.
func (s *Sweeper) Run(ctx context.Context) error {
	if !s.started.CompareAndSwap(false, true) {
		return fmt.Errorf("sweep: %w: Run works once", participationstore.ErrInvalid)
	}
	r := &round{
		Sweeper: s, visiting: map[participationstore.Key]struct{}{}, held: map[participationstore.Key]heldBack{},
		// Each visit sends at most two, and its place is free only after the second one was read. So no send ever waits.
		events: make(chan event, 2*s.config.Parallel),
	}
	defer r.visits.Wait()
	tick := time.NewTimer(0)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			r.look(ctx)
			tick.Reset(s.config.Every*9/10 + time.Duration(s.random.Int64N(int64(s.config.Every/5)+1)))
		case e := <-r.events:
			r.note(e)
			if r.waiting && r.claimed {
				r.look(ctx)
			}
		}
	}
}

// event is what a visit tells the loop: that it has claimed its call, and that it has ended.
type event struct {
	key      participationstore.Key
	ended    bool
	holdBack bool // the database has not stored when to look again
}

// heldBack is a call whose claim or pause the database did not take. Its pause is in memory only.
type heldBack struct {
	until time.Time
	pause time.Duration
	seen  time.Time // when the finder returned it last
}

// round is the schedule of one Run. Only its loop uses it; a visit sends events.
type round struct {
	*Sweeper
	visits   sync.WaitGroup
	events   chan event
	visiting map[participationstore.Key]struct{}
	// held remembers the calls that failed this way, also after their pause, until a claim succeeds or the finder does not return
	// them any more.
	held map[participationstore.Key]heldBack
	// waiting: the last look found more calls than there was a place for. claimed: a visit has claimed its call since then. Only both
	// together are a reason to look before the time: when every claim fails, the sweep must not run in a circle.
	waiting, claimed bool
	failing          bool // the last look had no answer
}

func (r *round) note(e event) {
	if !e.ended {
		r.claimed = true
		delete(r.held, e.key)
		return
	}
	delete(r.visiting, e.key)
	if e.holdBack {
		now, pause := time.Now(), r.config.RetryFirst
		if h, again := r.held[e.key]; again {
			pause = min(2*h.pause, r.config.RetryMost)
		}
		r.held[e.key] = heldBack{until: now.Add(pause), pause: pause, seen: now}
	}
}

// found forgets the calls that the finder has not returned for longer than the longest pause, so the map does not grow for ever.
func (r *round) found(keys []participationstore.Key) {
	now := time.Now()
	for _, key := range keys {
		if h, held := r.held[key]; held {
			h.seen = now
			r.held[key] = h
		}
	}
	maps.DeleteFunc(r.held, func(_ participationstore.Key, h heldBack) bool { return now.Sub(h.seen) > r.config.RetryMost })
}

// look asks for stranded calls and starts a visit for each free place.
//
// Calls that can never be claimed stay at the head of the list. Each is tried once in each longest pause, and the limit grows by
// their number, so younger calls are found and get a place. Two bounds remain. One answer has at most
// [participationstore.MostStranded] calls: behind that many failing ones nothing is found. And when more of them are due than the
// places can try in one longest pause, a younger call gets one only by chance. How many that are depends on the time of a claim that
// fails: with the lab values about 240 when it fails at once, and about 50 when it hangs for the time of a request (calculated;
// TestHowLongFailingClaimsDelayAYoungerCall shows both sides of it in virtual time).
func (r *round) look(ctx context.Context) {
	if len(r.visiting) == r.config.Parallel {
		return // the end of a visit looks again
	}
	// The calls that are visited or failed before can be at the head of the list, so they must not use up the limit.
	limit := min(r.config.Parallel+len(r.visiting)+len(r.held), participationstore.MostStranded)
	limited, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	keys, err := r.finder.Stranded(limited, r.config.Provider, r.prefix, limit)
	r.report(ctx, err)
	if ctx.Err() == nil { // a look that the end cut short says nothing about the database
		r.config.Metrics.Looked(err == nil)
	}
	if err == nil {
		r.found(keys)
	}
	r.waiting, r.claimed = len(keys) == limit, false
	// Without this the calls at the head would take every free place again as soon as their pauses are over. And two processes that
	// found the same calls would go for the same one.
	r.random.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	for _, key := range keys {
		_, visiting := r.visiting[key]
		if visiting || time.Now().Before(r.held[key].until) {
			continue
		}
		if len(r.visiting) == r.config.Parallel {
			r.waiting = true
			return
		}
		r.visiting[key] = struct{}{}
		r.visits.Go(func() {
			holdBack := r.visit(ctx, key, func() { r.events <- event{key: key} })
			r.events <- event{key: key, ended: true, holdBack: holdBack}
		})
	}
}

// report logs when the looks begin to fail and when they work again, not each time.
func (r *round) report(ctx context.Context, err error) {
	switch failing := err != nil; {
	case ctx.Err() != nil || failing == r.failing:
		return
	case failing:
		r.config.Log.Error("participation: the sweep cannot look for calls without an owner; their assistants are not removed", "error", err)
	default:
		r.config.Log.Info("participation: the sweep finds calls again")
	}
	r.failing = !r.failing
}
