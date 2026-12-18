//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import "testing"

// TestCalls places all calls of the lab in this order. The core repeats the INVITE of a failed call for about 30 seconds,
// so a complete run stops at its first failure. One case alone:
//
//	ims-lab-test isc -run 'TestCalls/busy/call-busy-originating$'
func TestCalls(t *testing.T) {
	runGroup(t, busyCalls, placeBusyCalls)
	runGroup(t, failingServerCalls, placeFailingServerCalls)
	runGroup(t, ringingCalls, placeRingingCalls)
	runGroup(t, restartCall, placeRestartCall)
	runGroup(t, nextServiceCalls, placeNextServiceCalls)
}

// In these calls the phone that is called is busy.
func placeBusyCalls(g *runningGroup) {
	g.withServer(func() {
		// The caller has a filter rule for calls by it, so the core asks our server.
		g.run("call-busy-originating", func(c caseRun) error {
			placed, err := c.dial("originating", "bypass", busy)
			if err != nil {
				return err
			}
			return firstProblem(placed.passedServer(1), placed.rangOnce(), placed.serverPassedInvite(originating))
		})

		// The callee has a filter rule for calls to it, so the core asks our server.
		g.run("call-busy-terminating", func(c caseRun) error {
			placed, err := c.dial("bypass", "terminating", busy)
			if err != nil {
				return err
			}
			return firstProblem(placed.passedServer(1), placed.rangOnce(), placed.serverPassedInvite(terminating))
		})

		// The caller has a rule only for calls to it, and the callee has none. So the core must not ask our server.
		g.run("call-busy-no-rule", func(c caseRun) error {
			placed, err := c.dial("terminating", "bypass", busy)
			if err != nil {
				return err
			}
			return firstProblem(placed.passedServer(0), placed.rangOnce(), placed.serverWasNotAsked())
		})
	})
}

// In these calls the phone rings. Then it answers, or the caller gives up.
func placeRingingCalls(g *runningGroup) {
	g.withServer(func() {
		g.run("call-answered-originating-caller-hangs-up", answeredCall{
			caller: "originating", callee: "bypass", phones: callerHangsUp, asked: []string{originating},
		}.place)
		g.run("call-answered-originating-callee-hangs-up", answeredCall{
			caller: "originating", callee: "bypass", phones: calleeHangsUp, asked: []string{originating},
		}.place)
		g.run("call-answered-terminating-caller-hangs-up", answeredCall{
			caller: "bypass", callee: "terminating", phones: callerHangsUp, asked: []string{terminating},
		}.place)
		g.run("call-answered-terminating-callee-hangs-up", answeredCall{
			caller: "bypass", callee: "terminating", phones: calleeHangsUp, asked: []string{terminating},
		}.place)
		g.run("call-answered-both-subscribers-caller-hangs-up", answeredCall{
			caller: "originating", callee: "terminating", phones: callerHangsUp, asked: []string{originating, terminating},
		}.place)

		// Until the final answer our server is on the way of the call. So it passes on the CANCEL and the ACK of the 487 too.
		g.run("call-cancelled-while-ringing", func(c caseRun) error {
			placed, err := c.dial("originating", "bypass", callerCancels)
			if err != nil {
				return err
			}
			return firstProblem(
				placed.serverCountedOnly(
					passedInvite(originating), passedAnswer,
					counter{"forwarded_request", "unknown", "CANCEL"}, counter{"forwarded_response", "unknown", "CANCEL"},
					counter{"forwarded_request", "unknown", "ACK"},
				),
				placed.rangOnce(), placed.passedServer(1), placed.stoppedRinging(),
			)
		})

		// The phone answers 503, and the core calls it again without our server. Nobody judges that yet.
		g.run("call-callee-answers-503", func(c caseRun) error {
			placed, err := c.dial("originating", "bypass", answers503)
			if err != nil {
				return err
			}
			what, err := placed.after503()
			if err == nil {
				c.log("OPEN, neither passed nor failed: %s", what)
			}
			return err
		})
	})
}

// answeredCall is a call that the callee answers and that one of the two ends.
type answeredCall struct {
	caller, callee string
	phones         scenario
	asked          []string // the sides for which the core asks our server
}

// place checks that our server takes part in the setup only. The ACK and the BYE go around it.
func (a answeredCall) place(c caseRun) error {
	placed, err := c.dial(a.caller, a.callee, a.phones)
	if err != nil {
		return err
	}
	counted := []counter{passedAnswer}
	for _, side := range a.asked {
		counted = append(counted, passedInvite(side))
	}
	hungUpOn := placed.callee
	if a.phones == calleeHangsUp {
		hungUpOn = placed.caller
	}
	return firstProblem(placed.serverCountedOnly(counted...), placed.rangOnce(), placed.passedServer(len(a.asked)),
		placed.wentAroundServer("ACK", placed.callee), placed.wentAroundServer("BYE", hungUpOn))
}
