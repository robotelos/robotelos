// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const cseqInvite = "CSeq: 1 INVITE"

func answered(status string) []message { return got("SIP/2.0 "+status+" Text", cseqInvite) }

func TestWhatFollowsA503IsTold(t *testing.T) {
	c := callWith(byCaller, passedAnswer)
	c.callee = slices.Concat(got(invite, ourVia), got(invite))
	c.caller = slices.Concat(answered("100"), answered("500"))
	text, err := c.after503()
	want := "the phone received 2 INVITEs (1. through our server, 2. without our server), the caller received 500, " +
		"and our server counted forwarded_request originating INVITE, forwarded_response unknown INVITE"
	if err != nil || text != want {
		t.Errorf("text = %q, %v\nwant %q", text, err, want)
	}
}

func TestA503WithoutEvidenceIsAProblem(t *testing.T) {
	for _, callee := range [][]message{nil, got(invite)} {
		_, err := call{token: testToken, caller: answered("500"), callee: callee}.after503()
		wantProblem(t, err, proofMissing, "no INVITE came to the phone through our server")
	}
	for name, caller := range map[string][]message{
		"nothing": nil, "only ringing": answered("180"), "answer to the CANCEL": got("SIP/2.0 200 OK", "CSeq: 1 CANCEL"),
		"another call": readTrace(traced("received", sip("other", "SIP/2.0 500 Text", cseqInvite))),
		"sent":         readTrace(traced("sent", sip(testToken, "SIP/2.0 500 Text", cseqInvite))),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := call{token: testToken, caller: caller, callee: got(invite, ourVia)}.after503()
			wantProblem(t, err, callNotCompleted, "no final answer")
		})
	}
	fell := call{token: testToken, caller: answered("500"), callee: got(invite, ourVia), before: counters{byCaller: 1}}
	_, err := fell.after503()
	wantProblem(t, err, wrongCounters, "fell from 1")
}

// second returns a time during the call with the restart.
func second(after float64) time.Time {
	return time.Date(2026, 12, 16, 15, 0, 0, 0, time.Local).Add(time.Duration(after * float64(time.Second)))
}

func at(after float64, direction, firstLine string) []message {
	return readTrace(tracedAt(second(after).Format("2006-01-02T15:04:05.000000"), direction, sip(testToken, firstLine, cseqInvite)))
}

// restartedCall is a call that rings after 0.2 seconds and is answered after 8. The server was killed and ready again after 2.
func restartedCall() (restart, call) {
	r := restart{
		firstPID: 70, secondPID: 80, killed: second(2), ready: second(2.5),
		first: counters{byCaller: 1, passedAnswer: 2}, second: counters{passedAnswer: 1},
	}
	return r, call{
		token:  testToken,
		caller: slices.Concat(at(0.1, "received", "SIP/2.0 100 Trying"), at(0.3, "received", "SIP/2.0 180 Ringing"), at(8.1, "received", "SIP/2.0 200 OK")),
		callee: slices.Concat(at(0.2, "received", invite), at(0.2, "sent", "SIP/2.0 180 Ringing"), at(8, "sent", "SIP/2.0 200 OK"),
			at(9, "sent", "SIP/2.0 200 OK"), at(8.2, "received", ack), at(8.7, "received", bye)),
	}
}

func TestACallRingsWhenBothPhonesHaveThe180(t *testing.T) {
	_, c := restartedCall()
	if !c.ringing() {
		t.Error("it does not ring")
	}
	for name, silent := range map[string]call{
		"the caller has none": {token: testToken, callee: c.callee}, "the callee sent none": {token: testToken, caller: c.caller, callee: got(invite)},
		"the callee received it": {token: testToken, caller: c.caller, callee: answered("180")}, "another call": {token: "other", caller: c.caller, callee: c.callee},
	} {
		if silent.ringing() {
			t.Errorf("%s: it rings", name)
		}
	}
}

func TestTheOutcomeOfARestartIsTold(t *testing.T) {
	wantOutcome := func(r restart, c call, want ...string) {
		t.Helper()
		if err := r.whileRinging(c); err != nil {
			t.Error(err)
		}
		for _, part := range want {
			if text := r.outcome(c); !strings.Contains(text, part) {
				t.Errorf("text = %q\nwant %q", text, part)
			}
		}
	}
	r, c := restartedCall()
	wantOutcome(r, c, "the call was connected through the new process. The new process was ready 500ms after the kill and 5.5s before the phone answered",
		"it counted forwarded_response unknown INVITE", "the caller received 100 180 200, the callee received INVITE ACK BYE")
	for _, counted := range []counters{nil, {passedAnswer: 1, byCaller: 1}} {
		r.second = counted
		wantOutcome(r, c, "but not only by the answer through the new process")
	}
	r.second = nil
	c.callee = c.callee[:3]
	wantOutcome(r, c, "the call was not connected", "it counted nothing")
}

func TestARestartAtAnotherTimeShowsNothing(t *testing.T) {
	for text, change := range map[string]func(*restart, *call){
		"the first process did not pass on":   func(r *restart, _ *call) { r.first = counters{toCallee: 1, passedAnswer: 1} },
		"pass on the INVITE and an answer":    func(r *restart, _ *call) { r.first = counters{byCaller: 1} },
		"the same process":                    func(r *restart, _ *call) { r.secondPID = 70 },
		"the phone did not ring before":       func(r *restart, _ *call) { r.killed = second(0.1) },
		"did not ring before the kill":        func(_ *restart, c *call) { c.callee = nil },
		"the phone sent no 200":               func(_ *restart, c *call) { c.callee = c.callee[:2] },
		"not ready before the phone answered": func(r *restart, _ *call) { r.ready = second(8.1) },
	} {
		t.Run(text, func(t *testing.T) {
			r, c := restartedCall()
			change(&r, &c)
			wantProblem(t, r.whileRinging(c), proofMissing, text)
		})
	}
}
