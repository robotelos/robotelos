// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const (
	nextMark = "X-Robotelos-Lab-Downstream: downstream"
	nextVia  = "Via: SIP/2.0/UDP robotelos-ims-downstream:5091;branch=z9hG4bKnext"
)

// The newest Via entry stands first. So this INVITE passed our server and then the next service.
var passedBoth = []string{coreVia, nextMark, nextVia, coreVia, ourVia, coreVia}

func TestTheNextServiceGetsTheCall(t *testing.T) {
	inOneLine := strings.Join([]string{nextVia, coreVia[len("Via: "):], ourVia[len("Via: "):]}, ", ")
	for _, c := range []struct {
		headers   []string
		afterOurs bool
	}{
		{passedBoth, true}, {[]string{nextMark, inOneLine}, true}, {[]string{coreVia, nextMark, nextVia}, false},
	} {
		if err := reached(got(invite, c.headers...)).nextServiceGotCall(c.afterOurs); err != nil {
			t.Errorf("%q: %v", c.headers, err)
		}
	}
}

func TestAnotherWayThanThroughTheNextServiceIsAProblem(t *testing.T) {
	for _, c := range []struct {
		name      string
		headers   []string
		afterOurs bool
		seen      observation
		text      string
	}{
		{"not at the next service", []string{coreVia, ourVia}, true, nextServiceNotReached, "did not get the call"},
		{"not at any service", []string{coreVia}, false, nextServiceNotReached, "did not get the call"},
		{"no mark", []string{nextVia, ourVia}, true, wrongPath, "0 marks and 1 Via"},
		{"no Via entry", []string{nextMark, ourVia}, true, wrongPath, "1 marks and 0 Via"},
		{"another port", []string{nextMark, strings.Replace(nextVia, "5091", "5060", 1), ourVia}, true, wrongPath, "1 marks and 0 Via"},
		{"two marks", []string{nextMark, nextMark, nextVia, ourVia}, true, wrongPath, "2 marks and 1 Via"},
		{"two Via entries", []string{nextMark, nextVia, nextVia, ourVia}, true, wrongPath, "1 marks and 2 Via"},
		{"the next service first", []string{ourVia, coreVia, nextMark, nextVia}, true, wrongPath, "before our server"},
		{"not at our server", []string{nextMark, nextVia, coreVia}, true, wrongPath, "0 times, expected 1"},
		{"also at our server", passedBoth, false, wrongPath, "1 times, expected 0"},
		{"twice at our server", append(slices.Clone(passedBoth), ourVia2), true, wrongPath, "2 times, expected 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantProblem(t, reached(got(invite, c.headers...)).nextServiceGotCall(c.afterOurs), c.seen, c.text)
		})
	}
	wantProblem(t, reached(got(invite, passedBoth...), got(invite, ourVia)).nextServiceGotCall(true), nextServiceNotReached, "did not get")
	for _, callee := range [][]message{nil, sent(invite), got(ack, passedBoth...), gotFromOtherCall("other", invite)} {
		wantProblem(t, reached(callee).nextServiceGotCall(true), phoneNotReached, "no INVITE of this call")
	}
}

func TestTheWayToThePhoneIsTold(t *testing.T) {
	served := "P-Served-User: <sip:a@lab>;sescase=orig"
	text := reached(got(invite, nextVia, ourVia, served, served)).wayToPhone()
	want := "the INVITE reached the phone with 2 P-Served-User headers and the Via entries " +
		"robotelos-ims-downstream:5091, robotelos-ims-as:5090"
	if text != want {
		t.Errorf("text = %q\nwant %q", text, want)
	}
}

func TestAControlNeedsAnErrorWithTheRightReason(t *testing.T) {
	if err := mustFail(errors.New("there is no call here"), "no call"); err != nil {
		t.Error(err)
	}
	if err := mustFail(nil, "no call"); err == nil || !strings.Contains(err.Error(), "the check passed") {
		t.Errorf("error = %v", err)
	}
	if err := mustFail(errors.New("something else"), "no call"); err == nil || !strings.Contains(err.Error(), "something else") {
		t.Errorf("error = %v", err)
	}
}
