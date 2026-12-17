//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"errors"
	"fmt"
)

// An operator can send one call to several services. Our server must hand the call back to the core, so that the next service
// gets it too.
func placeNextServiceCalls(g *runningGroup) {
	g.withServer(func() {
		// Both subscribers of these two calls have a rule for our server and then one for the next service.
		g.run("call-next-service-originating", func(c caseRun) error {
			return c.passesBothServices("chained", "bypass", originating)
		})
		g.run("call-next-service-terminating", func(c caseRun) error {
			return c.passesBothServices("bypass", "chained", terminating)
		})

		// The caller has a rule for the next service alone.
		g.run("call-next-service-only", func(c caseRun) error {
			placed, err := c.dial("downstream-only", "bypass", busy)
			if err != nil {
				return err
			}
			return firstProblem(placed.passedServer(0), placed.rangOnce(), placed.serverWasNotAsked(), placed.nextServiceGotCall(false))
		})
	})
	if g.everyCasePassed() {
		g.control(nextServiceCheckFails, checkFailsForOtherCalls)
	}
}

func (c caseRun) passesBothServices(caller, callee, side string) error {
	placed, err := c.dial(caller, callee, busy)
	if err != nil {
		return err
	}
	c.log("Recorded, not judged: %s", placed.wayToPhone())
	return firstProblem(placed.passedServer(1), placed.rangOnce(), placed.serverPassedInvite(side), placed.nextServiceGotCall(true))
}

// checkFailsForOtherCalls uses the check for calls that went another way. It must notice that. No new call is needed.
func checkFailsForOtherCalls() (string, error) {
	byCaller, toCallee := live.calls["call-busy-originating"], live.calls["call-busy-terminating"]
	both := live.calls["call-next-service-originating"]
	if byCaller.token == "" || toCallee.token == "" {
		return "", errors.New("it needs the calls of the group busy, so run that group too")
	}
	const notReached = "the next service did not get the call"
	evidence := fmt.Sprintf("the check failed for the calls with the Call-IDs %s-1, %s-1 and %s-1", byCaller.token, toCallee.token, both.token)
	return evidence, firstProblem(
		mustFail(byCaller.nextServiceGotCall(true), notReached),
		mustFail(toCallee.nextServiceGotCall(true), notReached),
		mustFail(both.nextServiceGotCall(false), "passed our server 1 times, expected 0"),
	)
}
