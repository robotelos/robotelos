// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The address of our Application Server in the filter rules.
const (
	serverHost = "robotelos-ims-as"
	serverPort = "5090"
	serverURI  = "sip:" + serverHost + ":" + serverPort

	// wrongHost is another name for our server. Under this name it refuses the calls of the core.
	wrongHost = "wrong.invalid"
)

var (
	serverVia = viaOf(serverHost+"|"+wrongHost, serverPort)
	viaBranch = regexp.MustCompile(`(?i);\s*branch=([^;\s]+)`)
)

// call is what the phones and the server saw of one call.
type call struct {
	token          string    // the random start of its Call-ID
	caller, callee []message // the traces of the two phones
	before, after  counters  // of the server
	captured       []datagram
	captureFailure error // the capture broke, so it can miss packets
}

// viaOf finds the Via entries of a server.
func viaOf(hosts, port string) *regexp.Regexp {
	hosts = strings.ReplaceAll(hosts, ".", `\.`)
	return regexp.MustCompile(`(?i)^SIP/2\.0/UDP[ \t]+(` + hosts + `):` + port + `[ \t]*(;.*)?$`)
}

// String names the call and tells what both phones received of it.
func (c call) String() string {
	return fmt.Sprintf("Call-ID %s-1, the caller received %s, the callee received %s",
		c.token, receivedNames(c.own(c.caller)), receivedNames(c.own(c.callee)))
}

// own returns the messages of this call. A phone can still receive late repeats of an earlier one.
func (c call) own(phone []message) []message {
	return slices.DeleteFunc(slices.Clone(phone), func(m message) bool { return !m.belongsTo(c.token) })
}

func receivedNames(phone []message) string {
	var names []string
	for _, m := range phone {
		if m.received {
			names = append(names, m.name())
		}
	}
	if names == nil {
		return "nothing"
	}
	return strings.Join(names, " ")
}

// problem is the error of this call. It always names the call.
func (c call) problem(seen observation, format string, args ...any) error {
	return problem(seen, "%s (%s)", fmt.Sprintf(format, args...), c)
}

// notCompleted is the error of a call that the phones did not bring to its end.
func (c call) notCompleted(reason error) error {
	if len(c.received(c.callee, "INVITE")) == 0 {
		return c.problem(phoneNotReached, "the call did not reach the phone: %v", reason)
	}
	return c.problem(callNotCompleted, "the call reached the phone, but %v", reason)
}

// received returns the requests of this call with this method that came to the phone.
func (c call) received(phone []message, method string) []message {
	return slices.DeleteFunc(slices.Clone(phone), func(m message) bool {
		return !m.received || m.name() != method || !m.belongsTo(c.token)
	})
}

// answers returns the answers to the INVITE of this call that the phone received, or those that it sent.
func (c call) answers(phone []message, received bool) []message {
	return slices.DeleteFunc(slices.Clone(phone), func(m message) bool {
		return m.received != received || !m.answersInvite() || !m.belongsTo(c.token)
	})
}

// finalAnswer is the status with which the call ended for the caller. It is empty when there was none.
func (c call) finalAnswer() string {
	for _, answer := range c.answers(c.caller, true) {
		if !strings.HasPrefix(answer.name(), "1") {
			return answer.name()
		}
	}
	return ""
}

// calleeSent returns when the callee first sent this status. The time is zero when it did not. A later one is a repeat.
func (c call) calleeSent(status string) time.Time {
	for _, answer := range c.answers(c.callee, false) {
		if answer.name() == status {
			return answer.at
		}
	}
	return time.Time{}
}

// ringing says whether the callee has sent its 180 and the caller has it.
func (c call) ringing() bool {
	return !c.calleeSent("180").IsZero() &&
		slices.ContainsFunc(c.answers(c.caller, true), func(m message) bool { return m.name() == "180" })
}

// rangOnce checks that one INVITE came to the callee. The callee uses TCP, so a second one is a second call and no repeat.
func (c call) rangOnce() error {
	if len(c.received(c.callee, "INVITE")) == 0 {
		return c.problem(phoneNotReached, "the callee received no INVITE of this call")
	}
	rings := 0 // an INVITE with another Call-ID rings too
	for _, m := range c.callee {
		if m.received && m.name() == "INVITE" {
			rings++
		}
	}
	if rings != 1 {
		return c.problem(phoneRangAgain, "the callee received %d INVITEs, so it rang more than once", rings)
	}
	return nil
}

// passedServer checks how often the INVITE passed our server on its way. Each time adds a Via entry with a new branch.
func (c call) passedServer(times int) error {
	invites := c.received(c.callee, "INVITE")
	if len(invites) == 0 {
		return c.problem(phoneNotReached, "the callee received no INVITE of this call")
	}
	for _, invite := range invites {
		entries := viasOf(invite, serverVia)
		branches := make(map[string]bool)
		for _, entry := range entries {
			if branch := viaBranch.FindStringSubmatch(entry); branch != nil {
				branches[strings.ToLower(branch[1])] = true
			}
		}
		if len(entries) != times || len(branches) != times {
			return c.problem(wrongPath, "the INVITE passed the Application Server %d times with %d different branches, expected %d",
				len(entries), len(branches), times)
		}
	}
	return nil
}

// wentAroundServer checks that the request came to this phone, and that our server was not on its way.
func (c call) wentAroundServer(method string, phone []message) error {
	requests := c.received(phone, method)
	if len(requests) == 0 {
		return c.problem(proofMissing, "the %s of this call did not arrive", method)
	}
	if slices.ContainsFunc(requests, func(m message) bool { return len(viasOf(m, serverVia)) > 0 }) {
		return c.problem(wrongPath, "the %s came through the Application Server", method)
	}
	return nil
}

// stoppedRinging checks that the callee was told about the cancel.
func (c call) stoppedRinging() error {
	if len(c.received(c.callee, "CANCEL")) == 0 {
		return c.problem(phoneRingsOn, "the callee received no CANCEL, so the phone rings on")
	}
	return nil
}

// endedByRule checks that the filter rule ended the call before it reached the phone. failure is the error of that call. The
// core of the lab answers 555 then.
func (c call) endedByRule(failure error) error {
	if failure == nil {
		return fmt.Errorf("the phone was reached, but its rule ends the call (%v)", c)
	}
	if observationOf(failure) != phoneNotReached || c.finalAnswer() != "555" {
		return fmt.Errorf("the call ended, but not because of the rule: %w", failure)
	}
	return nil
}

func viasOf(m message, server *regexp.Regexp) []string {
	return slices.DeleteFunc(m.vias(), func(entry string) bool { return !server.MatchString(entry) })
}
