// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"fmt"
	"slices"
	"strings"
)

// nextServiceMark is a header that the next service adds to a call (deploy/ims-lab/downstream.cfg).
const nextServiceMark = "x-robotelos-lab-downstream"

var nextServiceVia = viaOf(nextServiceHost, nextServicePort)

// nextServiceGotCall checks that the next service got the call once. afterOurs says whether our server got it before, or not
// at all.
func (c call) nextServiceGotCall(afterOurs bool) error {
	invites := c.received(c.callee, "INVITE")
	if len(invites) == 0 {
		return c.problem(phoneNotReached, "the callee received no INVITE of this call")
	}
	for _, invite := range invites {
		if err := c.passedNextService(invite, afterOurs); err != nil {
			return err
		}
	}
	return nil
}

func (c call) passedNextService(invite message, afterOurs bool) error {
	marks := len(invite.values(nextServiceMark))
	ours, next := viasOf(invite, serverVia), viasOf(invite, nextServiceVia)
	expected := 0
	if afterOurs {
		expected = 1
	}
	switch {
	case marks == 0 && len(next) == 0:
		return c.problem(nextServiceNotReached, "the next service did not get the call")
	case marks != 1 || len(next) != 1:
		return c.problem(wrongPath, "the INVITE has %d marks and %d Via entries of the next service, expected one of each", marks, len(next))
	case len(ours) != expected:
		return c.problem(wrongPath, "the INVITE passed our server %d times, expected %d", len(ours), expected)
	case afterOurs && slices.Index(invite.vias(), ours[0]) < slices.Index(invite.vias(), next[0]): // the newest stands first
		return c.problem(wrongPath, "the next service got the call before our server")
	}
	return nil
}

// wayToPhone tells which servers the INVITE passed, the last one first. Nobody judges that.
func (c call) wayToPhone() string {
	var ways []string
	for _, invite := range c.received(c.callee, "INVITE") {
		var servers []string
		for _, via := range invite.vias() {
			_, rest, _ := strings.Cut(via, " ") // after SIP/2.0/UDP
			server, _, _ := strings.Cut(rest, ";")
			servers = append(servers, server)
		}
		ways = append(ways, fmt.Sprintf("%d P-Served-User headers and the Via entries %s",
			len(invite.values("p-served-user")), strings.Join(servers, ", ")))
	}
	return "the INVITE reached the phone with " + strings.Join(ways, " and then with ")
}

// mustFail is for a control: the check must have failed, and for this reason.
func mustFail(found error, reason string) error {
	if found == nil {
		return fmt.Errorf("the check passed, but it must fail with %q", reason)
	}
	if !strings.Contains(found.Error(), reason) {
		return fmt.Errorf("the check must fail with %q, and it failed with: %w", reason, found)
	}
	return nil
}
