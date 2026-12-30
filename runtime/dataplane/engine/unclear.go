// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// What is tried again waits longer each time (robotelos/robotelos#1050, robotelos/robotelos#1051). The pause is worked out from the
// Operation, from how often it was sent and how long ago it last changed, so nothing more is stored and a restarted engine keeps it.

const (
	// maxPause is the longest pause between two tries of anything that is tried without end.
	maxPause = 5 * time.Minute
	// unclearAfter is how long an outcome may stay unknown before the person is told that it is.
	unclearAfter = 3 * time.Minute
	// requestedRoot is the prefix of the report that something was asked for and is not confirmed yet.
	requestedRoot = "r/requested/"
)

// reportPauses is how long the run waits after each failed try of a message that is not a question: the last try is about two minutes
// after the first, so that a short outage of the model is not noticed.
var reportPauses = [MaxReportAttempts - 1]time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 90 * time.Second}

// tryLater tells process to give the claim back for a pause; err is what went wrong, and nil when the failure is recorded already.
type tryLater struct {
	after time.Duration
	err   error
}

func (t *tryLater) Error() string {
	if t.err == nil {
		return fmt.Sprintf("engine: tried again in %s", t.after)
	}
	return t.err.Error()
}

func (t *tryLater) Unwrap() error { return t.err }

// resendPause is how much longer the run waits before it sends an Operation again whose answer was lost and of which there is no
// evidence. The second send comes at once: one lost answer is a passing fault. After that the pause doubles from a second up to maxPause.
func resendPause(o op) time.Duration {
	var pause time.Duration
	switch {
	case o.Capability == ReportCapability && !isAskReport(o.Key):
		pause = reportPauses[min(max(o.Attempt, 1), len(reportPauses))-1]
	case o.Capability == ReportCapability || o.Capability == ProgressCapability || o.Attempt < 2:
		return 0 // a question that cannot be told has its own way to the person (untold.go), and a progress line is not worth a wait
	default:
		pause = min(maxPause, time.Second<<min(o.Attempt-2, 10))
	}
	return pause - o.Age
}

// lookupFailed is what follows when the provider could not be asked for the evidence of o: the person is told once that the outcome is
// open when it has been for a while, and the provider is asked again after a pause that grows with the time it has been unknown.
func (e *Engine) lookupFailed(ctx context.Context, st *runState, o op, err error) error {
	if told, terr := e.tellUnclear(ctx, st, o); told || terr != nil {
		return terr
	}
	return lookLater(o, err)
}

// lookLater asks the provider for the evidence of o again after a pause that grows with the time its outcome has been unknown.
func lookLater(o op, err error) error {
	return &tryLater{after: min(maxPause, max(time.Second, o.Age/2)), err: fmt.Errorf("engine: look up %s: %w", o.Key, err)}
}

// tellUnclear tells the person once that what o asked for is not confirmed yet, when it is a step of the plan and was made longer ago
// than unclearAfter. It reports whether it did something. It is the message of a request the provider has only taken (later.go), under
// the same key, so nobody is told both. A cycle of a watch only reads, and the watch counts its failures.
func (e *Engine) tellUnclear(ctx context.Context, st *runState, o op) (bool, error) {
	if st.Plan == nil || !strings.HasPrefix(o.Key, "c/") || isWatchCycle(o) || o.SinceMade < unclearAfter {
		return false, nil
	}
	key := requestedRoot + o.Key
	rep, made := st.Ops[key]
	if !made {
		return true, e.reportRequested(ctx, st, key, o, e.objectiveOf(ctx, st), false)
	}
	switch rep.State {
	case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
		return true, e.advanceOp(ctx, st, rep)
	}
	return false, nil
}

// reportRequested makes the report key that what o asked for is not confirmed yet. early says that a cancel was refused for now and is
// sent again once the booking is confirmed (again.go).
func (e *Engine) reportRequested(ctx context.Context, st *runState, key string, o op, objective string, early bool) error {
	data := map[string]any{"objective": objective}
	if _, ends := e.ends(o.Capability); ends {
		data["cancel"] = true // what was asked for is that something is cancelled
	}
	if early {
		data["early"] = true
	}
	in, err := e.reportInput(st, key, st.Request.Text, "work.requested", data)
	if err != nil {
		return err
	}
	return e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
}
