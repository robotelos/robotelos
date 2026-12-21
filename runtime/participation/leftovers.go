// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

// Lister lists the resources on a media server.
type Lister interface {
	// List returns every resource whose name starts with prefix. The list is complete, or there is an error.
	List(ctx context.Context, prefix string) ([]string, error)
}

// LeftoverMedia is the media server that the search lists and removes from.
type LeftoverMedia interface {
	Lister
	participation.ResourceInventory
}

// UseFinder says which resource names belong to an open activation. [participationstore.Finder] is the one of the product. It never
// fails open: a login or a database that cannot see every open activation gives an error, not an empty answer.
type UseFinder interface {
	InUse(ctx context.Context, names []string) (map[string]struct{}, error)
}

// LeftoversConfig says where a [Leftovers] looks, and how often. Every field is needed, and none has a default.
type LeftoversConfig struct {
	Finder UseFinder
	Media  LeftoverMedia
	// Installation is the one of the sessions. Only a resource with its prefix is ever asked for or removed.
	Installation string
	// Every is the time between the end of one look and the start of the next, up to a tenth shorter or longer. Its shortest value is
	// not shorter than Settle, so that two good looks in a row are always far enough apart.
	Every time.Duration
	// Settle is the time that has to lie between two looks that found a resource unused before it is removed: from the end of the
	// answer of the database in the first to the start of the list in the second.
	Settle time.Duration
	// Parallel is how many removals run at once.
	Parallel int
	// Metrics hears the looks and the removals.
	Metrics SearchMetrics
	Log     *slog.Logger
}

func (c LeftoversConfig) check() error {
	for _, rule := range []struct {
		kept bool
		text string
	}{
		{c.Finder != nil && c.Media != nil, "no finder or no media server"},
		{c.Log != nil, "no log"},
		{c.Metrics != nil, "no metrics"},
		{c.Settle > 0 && c.Every > 0, "the time between two looks and the settle time are more than zero"},
		{c.Settle <= c.Every*9/10, "the shortest time between two looks is not shorter than the settle time"},
		{c.Parallel > 0 && c.Parallel <= participationstore.MostStranded, "the number of removals at once is 1 to 1000"},
	} {
		if !rule.kept {
			return fmt.Errorf("%w: %s", participationstore.ErrInvalid, rule.text)
		}
	}
	return nil
}

// Leftovers removes the resources of this installation that the media server has and that belong to no open activation, for example
// after the database was restored to a moment before they were made. It removes one only when two good looks in a row, at least
// Settle apart, found it unused. It writes nothing to the database. People's resources and those of other installations are never
// touched.
//
// It relies on this: every process that creates resources with this installation ID records them in this database first. The record
// in memory of labs and tests does not, so they must not share an installation ID with a search.
//
// Accepted limit (the product owner, 2026-12-21; docs/architecture/design-durable-participation.md, section 5): a process with the
// right installation ID on a wrong or empty database, or with a wrong search_path, cannot tell this from a restore and removes the
// live assistants of that installation.
type Leftovers struct {
	config   LeftoversConfig
	prefix   string
	random   *rand.Rand // only the loop of Run uses it
	searched chan struct{}
	started  atomic.Bool
}

// NewLeftovers returns a search that does nothing before [Leftovers.Run].
func NewLeftovers(c LeftoversConfig) (*Leftovers, error) {
	var seed [16]byte
	_, _ = cryptorand.Read(seed[:]) // it never returns an error since Go 1.24
	return newLeftovers(c, rand.New(rand.NewPCG(binary.NativeEndian.Uint64(seed[:8]), binary.NativeEndian.Uint64(seed[8:]))))
}

func newLeftovers(c LeftoversConfig, random *rand.Rand) (*Leftovers, error) {
	prefix, err := participation.ResourcePrefix(c.Installation)
	if err != nil {
		return nil, fmt.Errorf("leftovers: %w", err)
	}
	if err := c.check(); err != nil {
		return nil, fmt.Errorf("leftovers: %w", err)
	}
	return &Leftovers{config: c, prefix: prefix, random: random, searched: make(chan struct{})}, nil
}

// Searched is closed after two good looks in a row, the second at least Settle after the first, once the removals that the second one
// started have ended, with or without success. A failed look in between starts the row again. So it never closes before every
// leftover that was there at the first of the two looks was tried once.
//
// A leftover that cannot be removed does not hold it open, and neither does one that is first seen in the second look: the looks around
// the attach protect each call. The controller of robotelos/robotelos#532 has to wait for it before its first invitation after a
// start; nothing enforces that yet. It never closes once ctx of Run has ended, so a waiter also waits for its own ctx.
func (l *Leftovers) Searched() <-chan struct{} { return l.searched }

// Run looks until ctx ends, and returns nil when no goroutine of it is left. Run works once.
func (l *Leftovers) Run(ctx context.Context) error {
	if !l.started.CompareAndSwap(false, true) {
		return fmt.Errorf("leftovers: %w: Run works once", participationstore.ErrInvalid)
	}
	s := &search{Leftovers: l, sightings: newSightings(l.config.Settle)}
	tick := time.NewTimer(0)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			s.look(ctx)
			tick.Reset(l.config.Every*9/10 + time.Duration(l.random.Int64N(int64(l.config.Every/5)+1)))
		}
	}
}

// search is the state of one Run. Only its loop uses it.
type search struct {
	*Leftovers
	sightings *sightings
	failing   bool // the last look had no answer
	closed    bool // Searched is closed
}

// look lists the media server first and asks the database afterwards. This order is the safety: the row of an activation is committed
// before its create is sent, so a resource that was in the list has its row when the database is asked. A resource that is made
// between the two is not in the list.
func (s *search) look(ctx context.Context) {
	listedAt := time.Now()
	names, err := s.list(ctx)
	var inUse map[string]struct{}
	if err == nil {
		limited, cancel := context.WithTimeout(ctx, requestLimit)
		inUse, err = s.config.Finder.InUse(limited, names)
		cancel()
	}
	s.report(ctx, err)
	if ctx.Err() == nil { // a look that the end cut short says nothing about the media server or the database
		s.config.Metrics.Looked(err == nil)
	}
	if err != nil {
		s.sightings.failed()
		return
	}
	v := s.sightings.seen(listedAt, time.Now(), names, inUse)
	for _, name := range v.fresh {
		s.config.Log.Warn("participation: a resource of this installation belongs to no open activation; it is removed after a second look",
			"resource", name)
	}
	for _, name := range v.gone {
		s.config.Log.Info("participation: a leftover is gone", "resource", name)
	}
	s.remove(ctx, v.remove)
	if v.settled && !s.closed && ctx.Err() == nil { // removals that ctx cut short did not try each leftover
		s.closed = true
		close(s.searched)
	}
}

// list returns the names with the exact prefix of this installation, each once, whatever the Lister returned.
func (s *search) list(ctx context.Context) ([]string, error) {
	limited, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	all, err := s.config.Media.List(limited, s.prefix)
	if err != nil {
		return nil, fmt.Errorf("list the resources: %w", err)
	}
	once := map[string]bool{}
	var names []string
	for _, name := range all {
		if strings.HasPrefix(name, s.prefix) && !once[name] {
			once[name] = true
			names = append(names, name)
		}
	}
	return names, nil
}

// remove takes the leftovers out, at most Parallel at once, and returns when every removal has ended.
func (s *search) remove(ctx context.Context, names []string) {
	var removals sync.WaitGroup
	defer removals.Wait()
	places := make(chan struct{}, s.config.Parallel)
	for _, name := range names {
		select {
		case places <- struct{}{}:
		case <-ctx.Done():
			return
		}
		removals.Go(func() {
			defer func() { <-places }()
			limited, cancel := context.WithTimeout(ctx, requestLimit)
			defer cancel()
			err := s.config.Media.Remove(limited, name)
			if ctx.Err() != nil { // the end cut the request short
				return
			}
			s.config.Metrics.Removed(err == nil)
			if err != nil {
				s.config.Log.Warn("participation: a leftover was not removed; it is tried again at the next look", "resource", name, "error", err)
			}
		})
	}
}

// report logs when the looks begin to fail and when they work again, not each time.
func (s *search) report(ctx context.Context, err error) {
	switch failing := err != nil; {
	case ctx.Err() != nil || failing == s.failing:
		return
	case failing:
		s.config.Log.Error("participation: the search for leftovers cannot look; nothing is removed", "error", err)
	default:
		s.config.Log.Info("participation: the search for leftovers looks again")
	}
	s.failing = !s.failing
}
