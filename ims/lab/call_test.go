// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// wantProblem checks the observation and the text of an error.
func wantProblem(t *testing.T, err error, seen observation, text string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %s with %q", seen, text)
	}
	if observationOf(err) != seen || !strings.Contains(err.Error(), text) {
		t.Errorf("error = %s: %v\nwant %s with %q", observationOf(err), err, seen, text)
	}
}

func reached(callee ...[]message) call {
	return call{token: testToken, callee: slices.Concat(callee...)}
}

func TestAProblemTellsWhatBothPhonesReceivedOfThisCall(t *testing.T) {
	c := call{
		token:  testToken,
		caller: slices.Concat(sent(invite), gotFromOtherCall("other", busyHere), got("SIP/2.0 100 Trying"), got(busyHere), sent(ack)),
		callee: slices.Concat(got(invite), sent(busyHere), gotFromOtherCall("other", invite), got(ack)),
	}
	want := "Call-ID " + testToken + "-1, the caller received 100 486, the callee received INVITE ACK"
	wantProblem(t, c.passedServer(1), wrongPath, want)
	wantProblem(t, call{token: testToken}.rangOnce(), phoneNotReached, "the caller received nothing, the callee received nothing")
}

func TestACallThatDidNotEndSaysWhetherItReachedThePhone(t *testing.T) {
	reason := errors.New("SIPp failed")
	wantProblem(t, reached(got(invite)).notCompleted(reason), callNotCompleted, "reached the phone, but SIPp failed")
	wantProblem(t, reached().notCompleted(reason), phoneNotReached, "did not reach the phone: SIPp failed")
	wantProblem(t, reached(gotFromOtherCall("other", invite)).notCompleted(reason), phoneNotReached, "did not reach the phone")
}

func TestThePhoneRingsOnce(t *testing.T) {
	if err := reached(got(invite), sent(invite), got(ack)).rangOnce(); err != nil {
		t.Error(err)
	}
	for name, callee := range map[string][]message{
		"nothing": nil, "another call": gotFromOtherCall("other", invite), "sent by the phone": sent(invite),
		"no INVITE": got(ack), "a longer token": gotFromOtherCall(testToken+"0", invite),
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, reached(callee).rangOnce(), phoneNotReached, "no INVITE of this call")
		})
	}
	wantProblem(t, reached(got(invite), got(invite)).rangOnce(), phoneRangAgain, "received 2 INVITEs")
	wantProblem(t, reached(got(invite), gotFromOtherCall("other", invite)).rangOnce(), phoneRangAgain, "received 2 INVITEs")
}

func TestTheInviteShowsHowOftenItPassedTheServer(t *testing.T) {
	for _, c := range []struct {
		name   string
		vias   []string
		passes int
	}{
		{"around the server", []string{coreVia}, 0},
		{"once", []string{coreVia, ourVia}, 1},
		{"twice", []string{ourVia, coreVia, ourVia2}, 2},
		{"twice in one line", []string{ourVia + ", " + strings.TrimPrefix(ourVia2, "Via: ")}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			for expected := range 3 {
				err := reached(got(invite, c.vias...)).passedServer(expected)
				if expected != c.passes {
					wantProblem(t, err, wrongPath, "passed the Application Server")
				} else if err != nil {
					t.Error(err)
				}
			}
		})
	}
	wantProblem(t, reached(got(invite, ourVia, ourVia)).passedServer(2), wrongPath, "2 times with 1 different branches")
	wantProblem(t, reached(got(invite, ourVia), got(invite)).passedServer(1), wrongPath, "0 times")
	wantProblem(t, reached().passedServer(0), phoneNotReached, "no INVITE of this call")
}

func TestASimilarViaIsNotOurServer(t *testing.T) {
	for _, via := range []string{
		"Via: SIP/2.0/UDP xrobotelos-ims-as:5090", "Via: SIP/2.0/UDP robotelos-ims-as:50900",
		"Via: SIP/2.0/TCP robotelos-ims-as:5090", "Via: SIP/2.0/UDP 10.0.0.1;received=robotelos-ims-as:5090",
		"X-Via: SIP/2.0/UDP robotelos-ims-as:5090", "Via: SIP/2.0/UDP robotelos-ims-as.lab:5090",
	} {
		if err := reached(got(invite, via)).passedServer(0); err != nil {
			t.Errorf("%s: %v", via, err)
		}
	}
	if err := reached(got(invite, strings.ToUpper(ourVia))).passedServer(1); err != nil {
		t.Errorf("a name in upper case: %v", err)
	}
}

func TestALaterRequestGoesAroundTheServer(t *testing.T) {
	c := reached(got(ack, coreVia), got(bye, coreVia))
	if err := c.wentAroundServer("BYE", c.callee); err != nil {
		t.Error(err)
	}
	for name, phone := range map[string][]message{
		"nothing": nil, "another request": got(ack), "sent by the phone": sent(bye), "another call": gotFromOtherCall("other", bye),
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, reached().wentAroundServer("BYE", phone), proofMissing, "BYE of this call did not arrive")
		})
	}
	c = reached(got(ack, coreVia), got(ack, coreVia, ourVia))
	wantProblem(t, c.wentAroundServer("ACK", c.callee), wrongPath, "ACK came through the Application Server")
}

func TestACancelReachesThePhone(t *testing.T) {
	if err := reached(got(invite), got(cancel)).stoppedRinging(); err != nil {
		t.Error(err)
	}
	for name, callee := range map[string][]message{
		"nothing": got(invite), "another call": gotFromOtherCall("other", cancel), "sent by the phone": sent(cancel),
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, reached(callee).stoppedRinging(), phoneRingsOn, "no CANCEL")
		})
	}
}

func TestOnlyWordsOfTheListAreObservations(t *testing.T) {
	for _, seen := range observations {
		if found := observationOf(problem(seen, "text")); found != seen {
			t.Errorf("%s became %s", seen, found)
		}
	}
	for _, err := range []error{errors.New("phone-not-reached"), problem("sip:5550101@lab", "text")} {
		if found := observationOf(err); found != unexpectedError {
			t.Errorf("%v became %s", err, found)
		}
	}
}

func TestOnlyTheRuleEndsTheCallOfTheControl(t *testing.T) {
	notReached := problem(phoneNotReached, "SIPp failed")
	ended := func(status string) call { return call{token: testToken, caller: answered(status)} }
	if err := ended("555").endedByRule(notReached); err != nil {
		t.Error(err)
	}
	for name, err := range map[string]error{
		"the phone was reached":        ended("555").endedByRule(nil),
		"the phone rang first":         ended("555").endedByRule(problem(callNotCompleted, "SIPp failed")),
		"the caller is not known":      ended("404").endedByRule(notReached),
		"the caller gets no answer":    call{token: testToken}.endedByRule(notReached),
		"the lab failed, not the call": ended("555").endedByRule(errors.New("no SIPp")),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestAServerWithTheWrongNameIsFoundToo(t *testing.T) {
	c := reached(got(invite, "Via: SIP/2.0/UDP wrong.invalid:5090;branch=z9hG4bKas"))
	wantProblem(t, c.passedServer(0), wrongPath, "1 times")
	if err := reached(got(invite, "Via: SIP/2.0/UDP wrongxinvalid:5090")).passedServer(0); err != nil {
		t.Error(err)
	}
}
