// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"slices"
	"time"
)

// sightings is the memory of the search for leftovers between its looks. It does no I/O, and only the loop of [Leftovers.Run] uses it.
//
// A time of a look is the end of its answer from the database, and the time of a later look the start of its list. Both are taken from
// time.Now, so they keep the monotonic reading: a process that was frozen only makes the distance longer.
type sightings struct {
	settle time.Duration
	unused map[string]time.Time // each name that the database did not know, and the look that first found it so
	tried  map[string]bool      // the names that were given to a removal
	first  time.Time            // the first good look of the present row of good looks; zero when the last look failed
}

// outcome is what one good look means.
type outcome struct {
	fresh, remove, gone []string // first seen unused; to be removed now; tried before and not listed any more
	settled             bool     // this look ends a row of two good looks, at least settle apart
}

func newSightings(settle time.Duration) *sightings {
	return &sightings{settle: settle, unused: map[string]time.Time{}, tried: map[string]bool{}}
}

// failed forgets everything: a removal always needs two good looks in a row.
func (s *sightings) failed() {
	clear(s.unused)
	clear(s.tried)
	s.first = time.Time{}
}

// seen takes one good look. listed is the list that started at listed, inUse the answer of the database that ended at answered.
func (s *sightings) seen(listedAt, answered time.Time, listed []string, inUse map[string]struct{}) outcome {
	var v outcome
	here := map[string]bool{}
	for _, name := range listed {
		here[name] = true
		if _, used := inUse[name]; used {
			delete(s.unused, name)
			delete(s.tried, name)
			continue
		}
		since, known := s.unused[name]
		switch {
		case !known:
			s.unused[name] = answered
			v.fresh = append(v.fresh, name)
		case listedAt.Sub(since) >= s.settle:
			s.tried[name] = true
			v.remove = append(v.remove, name)
		}
	}
	for name := range s.unused {
		if !here[name] {
			delete(s.unused, name)
			if s.tried[name] {
				v.gone = append(v.gone, name)
			}
			delete(s.tried, name)
		}
	}
	slices.Sort(v.fresh)
	slices.Sort(v.remove)
	slices.Sort(v.gone)
	if s.first.IsZero() {
		s.first = answered
	} else {
		v.settled = listedAt.Sub(s.first) >= s.settle
	}
	return v
}
