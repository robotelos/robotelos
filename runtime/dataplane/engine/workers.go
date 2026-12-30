// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// An engine works on several runs side by side (robotelos/robotelos#1054), so that a slow provider holds up its own run only. The number
// of workers is fixed (Config.Workers). Two workers never have the same run: the claim is a lease in the database, as between two engine
// processes, and a pass that outlives its lease (a provider slower than that) is not taken for dead by the engine that is running it.
// Schedules and incoming news have a loop of their own, so that they are on time however busy the workers are.

// Run claims and processes runs until ctx ends or a hook simulates a crash. It returns after every worker has ended.
func (e *Engine) Run(ctx context.Context) error {
	// Open work stored without an owner, or before the environment was recorded, gets its owner and this engine's environment
	// (ADR 0065 decision 10). A failure only leaves it without one: it is then found by its conversation, as before.
	if n, err := FillOwners(ctx, e.cfg.DB, e.cfg.Environment); err != nil && ctx.Err() == nil {
		e.log.Error("engine could not fill the owners of open work", "owner", e.cfg.Owner, "error", err)
	} else if n > 0 {
		e.log.Info("engine filled the owners of open work", "rows", n)
	}
	all, stop := context.WithCancel(ctx)
	defer stop()
	crash := make(chan error, 1)
	var wg sync.WaitGroup
	loop := func(f func(context.Context) error) {
		wg.Go(func() {
			if err := f(all); err != nil {
				select {
				case crash <- err:
				default:
				}
				stop() // a crashed engine does no more work
			}
		})
	}
	// One idle worker at a time looks for work, so that more workers do not ask the database more often.
	turn := make(chan struct{}, 1)
	for range max(e.cfg.Workers, 1) {
		loop(func(ctx context.Context) error { return e.runWorker(ctx, turn) })
	}
	loop(e.runClock)
	wg.Wait()
	select {
	case err := <-crash:
		return err
	default:
		return ctx.Err()
	}
}

// runWorker processes one run after the other. It returns an error only when the engine crashed.
func (e *Engine) runWorker(ctx context.Context, turn chan struct{}) error {
	for ctx.Err() == nil {
		select {
		case turn <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		if err := e.pass(ctx, func() { <-turn }); errors.Is(err, ErrCrash) {
			return err
		} else if err != nil && ctx.Err() == nil {
			e.log.Error("engine pass failed", "owner", e.cfg.Owner, "error", err)
		}
	}
	return nil
}

// pass is one pass of a worker: it claims a run, gives the turn to the next worker and processes the run. Without a run it waits for the
// poll interval and gives the turn back then.
func (e *Engine) pass(ctx context.Context, giveTurn func()) error {
	giveTurn = sync.OnceFunc(giveTurn)
	defer giveTurn()
	end := sync.OnceFunc(e.passes.begin())
	defer end()
	c, err := e.claim(ctx)
	if c == nil {
		end() // waiting is no pass
		if err != nil && ctx.Err() == nil {
			e.log.Error("engine pass failed", "owner", e.cfg.Owner, "error", err)
		}
		e.rest(ctx)
		return nil
	}
	giveTurn()
	return e.work(ctx, *c)
}

// runClock starts the rounds of schedules that are due and takes the news that came in. It returns an error only when the engine crashed.
func (e *Engine) runClock(ctx context.Context) error {
	for ctx.Err() == nil {
		end := e.passes.begin()
		spawned, err := e.SpawnDue(ctx)
		if errors.Is(err, ErrCrash) {
			return err
		} else if err != nil && ctx.Err() == nil {
			e.log.Error("engine standing pass failed", "owner", e.cfg.Owner, "error", err)
		}
		told, terr := e.TellDue(ctx)
		if errors.Is(terr, ErrCrash) {
			return terr
		} else if terr != nil && ctx.Err() == nil {
			e.log.Error("engine telling pass failed", "owner", e.cfg.Owner, "error", terr)
		}
		took, oerr := e.TakeObservations(ctx)
		published, perr := false, error(nil)
		if e.cfg.Goals != nil {
			published, perr = e.cfg.Goals.PublishGoals(ctx)
		}
		end()
		if perr != nil && ctx.Err() == nil {
			e.log.Error("engine could not tell clients about goals", "owner", e.cfg.Owner, "error", perr)
		}
		if oerr != nil && ctx.Err() == nil {
			e.log.Error("engine inbox pass failed", "owner", e.cfg.Owner, "error", oerr)
		}
		if err != nil || terr != nil || oerr != nil || perr != nil || (!spawned && !told && !took && !published) {
			e.rest(ctx)
		}
	}
	return nil
}

// rest waits for the poll interval.
func (e *Engine) rest(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(e.cfg.Poll):
	}
}

// held are the runs that the workers of an engine are on.
type held struct {
	mu   sync.Mutex
	runs []string
}

func (h *held) add(run string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.runs = append(h.runs, run)
}

func (h *held) remove(run string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.runs = slices.DeleteFunc(h.runs, func(r string) bool { return r == run })
}

// list is the runs as an array of the database; a run id has no quote or comma.
func (h *held) list() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return "{" + strings.Join(h.runs, ",") + "}"
}

// passes are the passes that are running, each with the time it began.
type passes struct {
	mu      sync.Mutex
	started map[*time.Time]struct{}
}

// begin records a pass and returns what ends it.
func (p *passes) begin() (end func()) {
	at := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started == nil {
		p.started = map[*time.Time]struct{}{}
	}
	p.started[&at] = struct{}{}
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.started, &at)
	}
}

// PassRunningFor says how long the longest running pass has been running, and whether there is one, so that a pass that hangs is seen
// while the other workers go on. It is safe to call from any goroutine.
func (e *Engine) PassRunningFor() (time.Duration, bool) {
	e.passes.mu.Lock()
	defer e.passes.mu.Unlock()
	var longest time.Duration
	for at := range e.passes.started {
		longest = max(longest, time.Since(*at))
	}
	return longest, len(e.passes.started) > 0
}
