// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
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
	// stopWatchEnded: a watch reached its horizon without its condition. stopUnobservable: a watch could not read its source (observe.go).
	stopWatchEnded = "WATCH_ENDED"
	// stopMissed: a wait that says "skip" was woken late (observe.go).
	stopMissed       = "MISSED"
	stopUnobservable = "UNOBSERVABLE"
	// stopFrozen: the value of a watch did not change in as many readings as the step allowed, so the source is not live.
	stopFrozen = "FROZEN"
	// A step that names a booking by reference was refused before anything was written (resolve.go): no booking matches, or several do.
	// The run ends CANCELLED, so that nothing holds back a booking after it.
	stopBookingUnknown   = "BOOKING_UNKNOWN"
	stopBookingAmbiguous = "BOOKING_AMBIGUOUS"
	// stopBookingChanged: the booking pinned when the person was asked can no longer be cancelled as asked (resolve.go, bindPinned).
	stopBookingChanged = "BOOKING_CHANGED"
	// stopHeldByOther: another step of the lineage under the stored key of the resource came in between, so the step that supersedes it was
	// not created (resolve.go, design-cancel-with-approval.md, 3.7).
	stopHeldByOther = "HELD_BY_OTHER"
	// stopChanged: a fact the work rested on changed and the rest could not be planned again without leaving out part of the goal.
	stopChanged = "CHANGED"
	// stopCapabilityChanged: a capability was no longer what the plan was made for when its step was to be sent (fire.go).
	stopCapabilityChanged = "CAPABILITY_CHANGED"
	// stopApprovalWithdrawn: the allowance that approved a step was revoked, is over, or does not cover what is to be sent (allowance.go).
	stopApprovalWithdrawn = "APPROVAL_WITHDRAWN"
	// stopUnmet: the steps of the plan were carried out and the goal's criteria were not met (robotelos/robotelos#293).
	stopUnmet = "UNMET"
	// stopNothingFound: the steps were carried out and a search found nothing that fits (nothingfound.go).
	stopNothingFound = "NOTHING_FOUND"
	// stopUnanswered: a request was not answered in the time it had (later.go). It may still be confirmed.
	stopUnanswered = "UNANSWERED"
	// stopDisputed and stopCancelledWait: what was asked for was cancelled meanwhile (later.go).
	stopDisputed      = "DISPUTED"
	stopCancelledWait = "CANCELLED_WAIT"
	// stopTermsChanged and stopNothingToCancel: a cancel refused too early is not sent again (again.go).
	stopTermsChanged    = "TERMS_CHANGED"
	stopNothingToCancel = "NOTHING_TO_CANCEL"
	// stopUndoneWork: what the work had arranged was undone by the other side before the goal was reached (effects.go, robotelos#1006).
	stopUndoneWork = "UNDONE"
	// stopBudgetSpent (budget.go): the run used up its model calls.
)

// stopReportRoot is the key prefix of the report of a stopped run. There is one per reason and plan
// revision (stopReportKey), so a run that stops for the same reason twice under one plan tells the person once.
const stopReportRoot = "r/stop/"

// stopReportKey names the report of a stop: r/stop/<why> under the first plan, as before revisions existed, so the key of a report
// already in the ledger does not change; r/stop/<why>/<rev> after the plan was revised, so a second refusal after a revision is
// reported too (robotelos/robotelos#293). The limit: a report that was in flight across a deploy for a run that was already revised
// gets a new key after the deploy and could be sent twice. Every key keeps the prefix stopReportRoot.
func stopReportKey(st *runState, why string) string {
	key := stopReportRoot + strings.ToLower(why)
	if st.PlanRevision > 1 {
		key += "/" + strconv.Itoa(st.PlanRevision)
	}
	return key
}

// revisableStop says whether a run that stops for this reason is revisable: it stopped for a business reason that a revised plan
// could take up, and not for an operator (robotelos/robotelos#293). The person who started it can resume it by a change of its plan (step). It holds only when all of these do:
//   - the run is a goal_task run with a plan, and no stop of the person was applied to it;
//   - the reason is a refusal (stopRefused) or criteria that were not met (stopUnmet, stopNothingFound); the pause code alone is not enough,
//     because operation_failed is also raised as an internal stop;
//   - the report of this stop was delivered (SUCCEEDED), so the mark is never set before the person was told;
//   - every failed Operation that is not a progress line is a capability step of the plan (c/) that was refused with evidence that
//     nothing was done (NOT_APPLIED), and a refusal has at least one of them; a failed plan is classed as a refusal even when its
//     failed step has no such evidence, and that is not revisable;
//   - no capability step is UNKNOWN or DISPATCHING, or AUTHORIZED after an attempt: no effect is in doubt;
//   - no question (INPUT) or approval of the run is open: the questions of a plan are opened when the plan is adopted, the person cannot
//     answer a paused run (OpenObligations reads RUNNING runs only), and a resumed run would end at once when the question lapsed
//     (input_expired). The limit: a plan with a later INPUT step is not revisable after an earlier refusal, unless that step is a
//     handoff, whose question is opened only when it is reached.
func revisableStop(st *runState, why string) bool {
	if st == nil || st.Plan == nil || st.Request.Strategy == steps.StrategyReact || st.Abandon != nil {
		return false
	}
	if len(st.OpenInputs) > 0 {
		return false
	}
	for _, a := range st.Approvals {
		if a.Status == waitOpen {
			return false
		}
	}
	if why != stopRefused && why != stopUnmet && why != stopNothingFound && why != stopUnobservable && why != stopFrozen {
		return false
	}
	if rep, ok := st.Ops[stopReportKey(st, why)]; !ok || rep.State != steps.StateSucceeded {
		return false
	}
	refused := 0
	for _, o := range st.Ops {
		step := strings.HasPrefix(o.Key, "c/") && o.Kind == "capability"
		switch o.State {
		case steps.StateFailed:
			if isProgress(o.Key) {
				continue
			}
			if !step || o.OutcomeCode != codeNotApplied {
				return false
			}
			refused++
		case steps.StateUnknown, steps.StateDispatching:
			if step {
				return false
			}
		case steps.StateAuthorized:
			if step && o.Attempt > 0 {
				return false
			}
		}
	}
	return why == stopUnmet || why == stopNothingFound || refused > 0
}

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

// stopData is the data of the work.stopped report that stopWith writes: what the run was for, why it stopped, what it did and what may
// have been done; for a goal_task run that went on past a refusal, the steps it passed over (skipped, robotelos/robotelos#49), whatever
// the reason of the stop. extra is added last and wins over a key of the same name.
func (e *Engine) stopData(ctx context.Context, st *runState, why string, extra map[string]any) map[string]any {
	open := e.openRequests(st)
	data := map[string]any{
		"objective": e.objectiveOf(ctx, st), "reason": why, "effects": e.effectsOf(st),
		"uncertain": append(e.unreadableOf(st), open...),
	}
	for _, request := range open {
		if _, ok := request["cancel"]; ok {
			data["canCancel"] = true // a cancel is offered, at the terms each request names
		}
	}
	maps.Copy(data, e.stopSkipped(st))
	maps.Copy(data, extra)
	return data
}

// stopWith is stop with more data for the report (the facts of the bookings a reference matched).
func (e *Engine) stopWith(ctx context.Context, st *runState, code, reason, why string, extra map[string]any) (bool, error) {
	// The code is part of the report, so that what ended the run can be read from the run's own record and not only from telemetry.
	extra = maps.Clone(extra)
	if extra == nil {
		extra = map[string]any{}
	}
	if _, set := extra["code"]; !set {
		extra["code"] = code
	}
	key := stopReportKey(st, why)
	rep, made := st.Ops[key]
	switch {
	case !made:
		in, err := e.reportInput(st, key, st.Request.Text, "work.stopped", e.stopData(ctx, st, why, extra))
		if err != nil {
			return false, err
		}
		e.tel.stopReport(ctx, why)
		return true, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	case rep.State == steps.StateAuthorized || rep.State == steps.StateDispatching || rep.State == steps.StateUnknown:
		return true, e.advanceOp(ctx, st, rep)
	}
	if why == stopDeclined || why == stopExpired || why == stopWatchEnded || why == stopMissed || why == stopBookingUnknown || why == stopBookingAmbiguous || why == stopBookingChanged ||
		why == stopHeldByOther || why == stopBudgetSpent {
		// The person decided, or did not answer, or the run used up its budget: the run ends, it is not paused for someone to look at.
		return true, e.cancelAfterStop(ctx, st, strings.ToLower(why))
	}
	// The mark is decided here, after the report: a report that failed is not SUCCEEDED, so the run is not revisable (and the step
	// loop pauses it as report_failed first).
	return false, e.pauseRun(ctx, st, code, reason, revisableStop(st, why))
}

// resumeForChange takes up a run that stopped revisable because the person who started it asked for a change of its plan
// (robotelos/robotelos#293). It is one decision, fenced by the epoch, the progress version and the fact sequence: the run is RUNNING
// again and no longer revisable, and the change is then planned by replanning as for a run that never stopped. A refusal of the change
// stops the run again through stop, with the same report key while the plan revision did not advance, so the person is not told twice.
//
// A change of a fact (FACT_CHANGED) that reached the run just before it paused is dismissed in silence, as dismissChange does, and the
// run stays paused and revisable: refuseReplan would leave a report in a PAUSED run that is never sent, and a pending fact would make
// every later change of the person be refused as one already pending.
func (e *Engine) resumeForChange(ctx context.Context, st *runState) error {
	if st.Replan.factChanged() {
		return e.dismissChange(ctx, st, "PAUSED")
	}
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_runs SET status = 'RUNNING', revisable = false, pause_reason = '', wake_at = now()
			 WHERE run_id = $1 AND status = 'PAUSED' AND revisable`, st.ID); err != nil {
			return fmt.Errorf("engine: take up run %s for a change: %w", st.ID, err)
		}
		return nil
	})
	if err == nil {
		e.log.Info("run taken up for a change", "run", st.ID, "command", st.Replan.ID)
		// The documented span event of a command (docs/architecture/observability.md), with an outcome of its own: no new event name.
		event(ctx, "robotelos.command.applied", obs.KeyKind.String(st.Replan.kindLabel()), obs.KeyOutcome.String("resumed"))
	}
	return err
}
