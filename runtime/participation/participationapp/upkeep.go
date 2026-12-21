// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/participation"
	"github.com/robotelos/robotelos/runtime/participation/participationmetrics"
	"github.com/robotelos/robotelos/voice/asterisk"
)

// part is one piece of work that runs until its context ends.
type part struct {
	name string
	run  func(context.Context) error
}

// upkeep is what the process does: the sweep, the search for leftovers and the gauges of the metrics.
type upkeep struct {
	parts []part
	// watch registers the gauges and returns the function that unregisters them. It is nil in tests of the rules of run.
	watch func() (stop func() error, err error)
	// early is called when a part ends before it was asked to, before the other parts are told to stop. It is nil in most tests.
	early func()
}

// upkeepParts are what newUpkeep builds from.
type upkeepParts struct {
	cfg     config
	owner   string
	store   *participationstore.Store
	finder  *participationstore.Finder
	media   *asterisk.Client
	metrics *participationmetrics.Metrics
	log     *slog.Logger
}

// newUpkeep builds the sweep and the search, so that a setting they refuse is found before the first connection. Nothing runs yet, and the
// gauges are not registered: a collection of them would ask the database before the logins are proved.
func newUpkeep(p upkeepParts) (*upkeep, error) {
	sweeper, err := participation.NewSweeper(participation.SweepConfig{
		Store: p.store, Finder: p.finder, Owner: p.owner, Installation: p.cfg.installation, Provider: p.cfg.provider, Inventory: p.media,
		Renew: p.cfg.renew, Every: p.cfg.sweepEvery, Parallel: p.cfg.sweepParallel, Attempt: p.cfg.sweepAttempt,
		RetryFirst: p.cfg.sweepRetryFirst, RetryMost: p.cfg.sweepRetryMost, Metrics: p.metrics.Sweep(), Log: p.log,
	})
	if err != nil {
		return nil, fmt.Errorf("the sweep: %w", err)
	}
	// The search uses the settle time of the store: it is one property of the media server.
	search, err := participation.NewLeftovers(participation.LeftoversConfig{
		Finder: p.finder, Media: p.media, Installation: p.cfg.installation, Every: p.cfg.searchEvery, Settle: p.cfg.timing.Settle,
		Parallel: p.cfg.searchParallel, Metrics: p.metrics.Search(), Log: p.log,
	})
	if err != nil {
		return nil, fmt.Errorf("the search: %w", err)
	}
	return &upkeep{
		parts: []part{{"sweep", sweeper.Run}, {"search", reportFirstSearch(search, p.log)}},
		watch: func() (func() error, error) {
			stop, err := p.metrics.Watch(p.finder, p.log)
			if err != nil {
				return nil, fmt.Errorf("watch the gauges: %w", err)
			}
			return stop, nil
		},
	}, nil
}

// reportFirstSearch runs the search and logs once when its first two looks are done. Its goroutine ends before the part returns.
func reportFirstSearch(l *participation.Leftovers, log *slog.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		var reporter sync.WaitGroup
		defer reporter.Wait()
		ctx, cancel := context.WithCancel(ctx) // a search that ends alone must not leave the reporter waiting
		defer cancel()
		reporter.Go(func() {
			select {
			case <-l.Searched():
				log.Info("participation: the first search for leftovers has ended")
			case <-ctx.Done():
			}
		})
		return l.Run(ctx)
	}
}

// run registers the gauges and runs every part until ctx ends, and returns when no goroutine of it is left. A part that ends before ctx
// does is an error: the process would not do what it promises, so the other parts are stopped, too.
func (u *upkeep) run(ctx context.Context) (result error) {
	if u.watch != nil {
		stop, err := u.watch()
		if err != nil {
			return err
		}
		defer func() { result = errors.Join(result, stop()) }()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	type ended struct {
		name string
		err  error
	}
	endings := make(chan ended, len(u.parts)) // a part never waits to report
	var parts sync.WaitGroup
	for _, p := range u.parts {
		parts.Go(func() { endings <- ended{p.name, p.run(ctx)} })
	}
	var failures []error
	for range u.parts {
		e := <-endings
		if ctx.Err() == nil { // nobody asked it to end
			if u.early != nil {
				u.early()
			}
			cancel(fmt.Errorf("the %s ended early", e.name))
			failures = append(failures, fmt.Errorf("the %s ended before it was asked to: %w", e.name, orEnded(e.err)))
		} else if e.err != nil {
			failures = append(failures, fmt.Errorf("the %s: %w", e.name, e.err))
		}
	}
	parts.Wait()
	return errors.Join(failures...)
}

// errEnded names the reason when a part ended without an error although nobody asked it to.
var errEnded = errors.New("it returned without an error")

func orEnded(err error) error {
	if err == nil {
		return errEnded
	}
	return err
}
