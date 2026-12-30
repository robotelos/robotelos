// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import "slices"

// group is a part of a run whose cases pass together. They pass only after its controls, because a control can still show
// that a pass was worth nothing.
type group struct {
	name     string
	cases    []string // the IDs of ims/compat/catalog
	controls []string
}

const (
	// serverStops is the control of every group that shares one server: it still runs, and it ends without an error.
	serverStops = "the server stops without an error"
	// ruleEndsCall is a call that must not reach the phone, because its filter rule says so.
	ruleEndsCall = "the checks notice a call that the rule ends"
	// nextServiceCheckFails uses the check of the next service for calls that did not go there.
	nextServiceCheckFails = "the check of the next service notices a call that did not get there"
)

// openCases are recorded, and nobody judges them yet. They never pass.
var openCases = []string{"call-callee-answers-503", "call-as-restarted-while-ringing"}

const openReason = "recorded and not judged yet"

// A complete run places the calls in this order.
var (
	busyCalls = group{
		name:     "busy",
		cases:    []string{"call-busy-originating", "call-busy-terminating", "call-busy-no-rule"},
		controls: []string{serverStops},
	}
	failingServerCalls = group{
		name: "failing-server",
		cases: []string{
			"call-as-stopped-originating",
			"call-as-refusing-originating",
			"call-as-refusing-terminating",
			"call-as-stopped-terminating",
			"call-as-paused-originating",
			"call-as-paused-terminating",
		},
		controls: []string{ruleEndsCall},
	}
	ringingCalls = group{
		name: "ringing",
		cases: []string{
			"call-answered-originating-caller-hangs-up",
			"call-answered-originating-callee-hangs-up",
			"call-answered-terminating-caller-hangs-up",
			"call-answered-terminating-callee-hangs-up",
			"call-answered-both-subscribers-caller-hangs-up",
			"call-cancelled-while-ringing",
			"call-callee-answers-503",
		},
		controls: []string{serverStops},
	}
	restartCall      = group{name: "restart", cases: []string{"call-as-restarted-while-ringing"}}
	nextServiceCalls = group{
		name:     "next-service",
		cases:    []string{"call-next-service-originating", "call-next-service-terminating", "call-next-service-only"},
		controls: []string{serverStops, nextServiceCheckFails},
	}
)

// allGroups are the groups of a complete run.
var allGroups = []group{busyCalls, failingServerCalls, ringingCalls, restartCall, nextServiceCalls}

// steps returns what has to run to its end before the cases pass.
func (g group) steps() []string { return slices.Concat(g.cases, g.controls) }
