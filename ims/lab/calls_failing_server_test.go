//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import "errors"

// Our server fails in these calls. The filter rules of both subscribers say that the call then goes on without it. So the
// phone must ring once, and the proof must show that the core did ask our server.
func placeFailingServerCalls(g *runningGroup) {
	byCaller := failingServerCall{caller: "originating", callee: "bypass", side: originating}
	toCallee := failingServerCall{caller: "bypass", callee: "terminating", side: terminating}

	g.run("call-as-stopped-originating", byCaller.stopped)
	g.run("call-as-refusing-originating", byCaller.refusing)
	g.run("call-as-refusing-terminating", toCallee.refusing)
	g.run("call-as-stopped-terminating", toCallee.stopped)
	g.run("call-as-paused-originating", byCaller.paused)
	g.run("call-as-paused-terminating", toCallee.paused)

	if g.everyCasePassed() {
		g.control(ruleEndsCall, func() (string, error) { return callEndsByRule(g.caseRun("control-rule-ends-call")) })
	}
}

// failingServerCall is a call between two subscribers. side says which of them has the filter rule for our server.
type failingServerCall struct{ caller, callee, side string }

// stopped: no process listens on the address of our server.
func (f failingServerCall) stopped(c caseRun) error {
	placed, err := c.dialWithCapture(f.caller, f.callee, busy)
	if err != nil {
		return err
	}
	return firstProblem(placed.passedServer(0), placed.rangOnce(), placed.coreAsked(live.scscfIP, live.runnerIP))
}

// refusing: our server runs under a wrong name. It does not know its own address in the request, so it answers 500.
func (f failingServerCall) refusing(c caseRun) error {
	return c.withServer(wrongHost, func() error {
		placed, err := c.dial(f.caller, f.callee, busy)
		if err != nil {
			return err
		}
		return firstProblem(placed.passedServer(0), placed.rangOnce(), placed.serverRefused(f.side))
	})
}

// paused: our server has the port, but it does not run. To the core it looks overloaded.
func (f failingServerCall) paused(c caseRun) error {
	server, err := live.startServer(c.ctx, serverHost)
	if err != nil {
		return err
	}
	// It is killed and never goes on. Otherwise it would pass on the old INVITE during a later call.
	defer server.kill()
	before, err := server.pause()
	if err != nil {
		return err
	}
	failure := f.stopped(c) // the checks are the same
	// A server that ran again during the call was not a paused server, so the call would prove nothing.
	return errors.Join(failure, stayedPaused(before, server.state()))
}

// callEndsByRule is a call to a subscriber whose rule ends the call when our server fails. The phone stays silent, so it shows
// that the checks above notice a phone that was not reached.
func callEndsByRule(c caseRun) (string, error) {
	placed, failure := c.dialWithCapture("bypass", "ending", busy)
	return placed.String(), firstProblem(placed.endedByRule(failure), placed.coreAsked(live.scscfIP, live.runnerIP))
}
