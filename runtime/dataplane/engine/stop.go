// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"maps"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// Why a run stopped by itself, as the person is told. The words are the narrator's
// (narrator.StopRefused and the others); the engine keeps its own copy of the codes because it
// names facts by their kind and does not import the narrator.
const (
	stopRefused    = "REFUSED"
	stopUncertain  = "UNCERTAIN"
	stopNotAllowed = "NOT_ALLOWED"
	stopInternal   = "INTERNAL"
	stopDeclined   = "DECLINED"
	stopExpired    = "EXPIRED"
	// A step that names a booking by reference was refused before anything was written (resolve.go): no booking matches, or several do.
	// The run ends CANCELLED, so that nothing holds back a booking after it.
	stopBookingUnknown   = "BOOKING_UNKNOWN"
	stopBookingAmbiguous = "BOOKING_AMBIGUOUS"
	// stopBookingChanged: the booking pinned when the person was asked can no longer be cancelled as asked (resolve.go, bindPinned).
	stopBookingChanged = "BOOKING_CHANGED"
	// stopChanged: a fact the work rested on changed and the rest could not be planned again without leaving out part of the goal.
	stopChanged = "CHANGED"
)

// stopReportRoot is the key prefix of the report of a stopped run. There is one per reason, so a
// run that stops for the same reason twice tells the person once.
const stopReportRoot = "r/stop/"

// stop ends a run that cannot go on, and first tells the person. A run that pauses in silence is a
// run the person waits for in vain: the report is an Operation like any other (an intent is
// recorded before anything is sent, and its key is stable), and the pause follows once it has
// been posted, or once it failed, so that a report that cannot be made does not keep the run from
// stopping. The reason says why in a word from a closed set; the text of an error never reaches
// the person.
//
// It reports whether it did something: writing the report and delivering it are steps of the run,
// the pause that follows is not.
func (e *Engine) stop(ctx context.Context, st *runState, code, reason, why string) (bool, error) {
	return e.stopWith(ctx, st, code, reason, why, nil)
}

// stopWith is stop with more data for the report (the facts of the bookings a reference matched).
func (e *Engine) stopWith(ctx context.Context, st *runState, code, reason, why string, extra map[string]any) (bool, error) {
	key := stopReportRoot + strings.ToLower(why)
	rep, made := st.Ops[key]
	switch {
	case !made:
		data := map[string]any{
			"objective": e.objectiveOf(ctx, st), "reason": why, "effects": e.effectsOf(st),
			"uncertain": e.unreadableOf(st),
		}
		maps.Copy(data, extra)
		in, err := e.reportInput(st, key, st.Request.Text, "work.stopped", data)
		if err != nil {
			return false, err
		}
		e.tel.stopReport(ctx, why)
		return true, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	case rep.State == steps.StateAuthorized || rep.State == steps.StateDispatching || rep.State == steps.StateUnknown:
		return true, e.advanceOp(ctx, st, rep)
	}
	if why == stopDeclined || why == stopExpired || why == stopBookingUnknown || why == stopBookingAmbiguous || why == stopBookingChanged {
		// The person decided, or did not answer: the run ends, it is not paused for someone to look at.
		return true, e.cancelAfterStop(ctx, st, strings.ToLower(why))
	}
	return false, e.pause(ctx, st, code, reason)
}
