// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"errors"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

// VisitOutcome is how one visit of a [Sweeper] to one call ended. A visit has one outcome, or none.
type VisitOutcome string

const (
	// VisitCleaned: the call was given back. Its assistant is proven gone, or an operator wrote it off during the visit.
	VisitCleaned VisitOutcome = "cleaned"
	// VisitFailed: the sweep owned the call, and the try ended without a confirmed release.
	VisitFailed VisitOutcome = "failed"
	// VisitNotClaimed: the claim failed, so nothing was removed.
	VisitNotClaimed VisitOutcome = "not_claimed"
	// VisitTakenOver: another process has the call.
	VisitTakenOver VisitOutcome = "taken_over"
)

// SweepMetrics hears what a [Sweeper] does. Its methods return at once and are safe for concurrent use.
type SweepMetrics interface {
	// Looked is called after each look for calls that has an answer (ok) or none, except when the context of Run has ended.
	Looked(ok bool)
	// Visited is called once for each visit that has an outcome. A visit that the context of Run ended before it was given back has none.
	Visited(outcome VisitOutcome)
}

// SearchMetrics hears what a [Leftovers] does. Its methods return at once and are safe for concurrent use.
type SearchMetrics interface {
	// Looked is called after each look, which is the list of the media server and the question to the database, except when the
	// context of Run has ended.
	Looked(ok bool)
	// Removed is called after each request to the media server to remove a leftover, except when the context of Run has ended. ok is
	// no proof that the resource is gone.
	Removed(ok bool)
}

// visitEnd is what is known when a visit ends. It alone decides the outcome.
type visitEnd struct {
	claimErr error // the error of the claim or of what followed it, before the cleanup
	claimed  bool  // the try was counted, so the sweep owned the call
	released bool  // Release succeeded
	stopping bool  // the context of Run had ended when the try ended
	over     bool  // after a failed release: another process has the call
}

// outcome returns the outcome of the visit, and false when it has none. The rows are in the order that decides.
func (e visitEnd) outcome() (VisitOutcome, bool) {
	switch {
	case e.released: // also when the context ended meanwhile: the call is given back
		return VisitCleaned, true
	case e.stopping:
		return "", false
	case e.over || (!e.claimed && errors.Is(e.claimErr, participationstore.ErrOwned)):
		return VisitTakenOver, true
	case !e.claimed && e.claimErr != nil:
		return VisitNotClaimed, true
	default:
		return VisitFailed, true
	}
}
