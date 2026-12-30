// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"fmt"
	"maps"
	"strings"
	"time"
)

// Nobody judges two calls yet. This file tells what became of them. It returns an error only when the call shows nothing about
// our server.

// after503 tells what the core did after the phone answered 503.
func (c call) after503() (string, error) {
	var ways []string
	throughOurs := false
	for i, invite := range c.received(c.callee, "INVITE") {
		way := "without our server"
		if len(viasOf(invite, serverVia)) > 0 {
			way, throughOurs = "through our server", true
		}
		ways = append(ways, fmt.Sprintf("%d. %s", i+1, way))
	}
	if !throughOurs {
		return "", c.problem(proofMissing, "the proof is missing: no INVITE came to the phone through our server")
	}
	final := c.finalAnswer()
	if final == "" {
		return "", c.problem(callNotCompleted, "the caller received no final answer")
	}
	up, err := c.rose()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("the phone received %d INVITEs (%s), the caller received %s, and our server counted %s",
		len(ways), strings.Join(ways, ", "), final, listCounters(maps.Keys(up))), nil
}

// restart describes a server that was killed and started again during a call. Each of the two processes counts from zero.
type restart struct {
	firstPID, secondPID int
	first, second       counters
	killed              time.Time // read just before the kill, so a 180 with an earlier time came before the kill
	ready               time.Time
}

// whileRinging checks that our server was killed and ready again while the phone rang.
func (r restart) whileRinging(c call) error {
	rang, answered := c.calleeSent("180"), c.calleeSent("200")
	missing := ""
	switch {
	case r.first[passedInvite(originating)] == 0 || r.first[passedAnswer] == 0:
		missing = "the first process did not pass on the INVITE and an answer"
	case r.firstPID == r.secondPID:
		missing = "the same process served the whole call"
	case rang.IsZero() || !rang.Before(r.killed):
		missing = "the phone did not ring before the kill"
	case answered.IsZero():
		missing = "the phone sent no 200"
	case !r.ready.Before(answered):
		missing = "the new process was not ready before the phone answered"
	default:
		return nil
	}
	return c.problem(proofMissing, "the proof is missing: %s", missing)
}

// outcome tells what became of the call. The caller has checked whileRinging.
func (r restart) outcome(c call) string {
	onlyAnswers := r.second[passedAnswer] > 0
	for key := range r.second {
		if key.method == "INVITE" && key != passedAnswer {
			onlyAnswers = false
		}
	}
	connected := "the call was connected, but not only by the answer through the new process"
	switch {
	case len(c.received(c.callee, "ACK")) == 0:
		connected = "the call was not connected"
	case onlyAnswers:
		connected = "the call was connected through the new process"
	}
	return fmt.Sprintf("%s. The new process was ready %v after the kill and %v before the phone answered, and it counted %s (%v)",
		connected, r.ready.Sub(r.killed).Round(time.Millisecond), c.calleeSent("200").Sub(r.ready).Round(time.Millisecond),
		listCounters(maps.Keys(r.second)), c)
}
