// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	testToken = "5f1d9c0a7b3e4d21"
	ourVia    = "Via: SIP/2.0/UDP robotelos-ims-as:5090;branch=z9hG4bKas"
	ourVia2   = "Via: SIP/2.0/UDP robotelos-ims-as:5090;received=172.22.0.22;branch=z9hG4bKtwo"
	coreVia   = "Via: SIP/2.0/UDP 172.22.0.20:6060;branch=z9hG4bKcore"

	invite   = "INVITE sip:callee@lab SIP/2.0"
	ack      = "ACK sip:callee@lab SIP/2.0"
	bye      = "BYE sip:callee@lab SIP/2.0"
	cancel   = "CANCEL sip:callee@lab SIP/2.0"
	busyHere = "SIP/2.0 486 Busy Here"
)

// sip writes a message of the call with this token, with more headers after the first line.
func sip(token, firstLine string, more ...string) string {
	lines := append([]string{firstLine}, more...)
	lines = append(lines, "Call-ID: "+token+"-1@172.22.0.18", "Content-Length: 0", "", "")
	return strings.Join(lines, "\r\n")
}

// traced writes a message in the form of the trace of SIPp v3.8.0 (src/socket.cpp).
func traced(direction, text string) string {
	return tracedAt("2026-12-16T15:00:00.000000", direction, text)
}

func tracedAt(time, direction, text string) string {
	return fmt.Sprintf("%s %s\nTCP message %s [%d] bytes:\n\n%s\n",
		strings.Repeat("-", 47), time, direction, len(text), text)
}

// mustRead is for the traces that these tests write themselves.
func mustRead(trace string) []message {
	messages, err := readTrace(trace)
	if err != nil {
		panic(err)
	}
	return messages
}

// got and sent return a trace with one message of the test call.
func got(firstLine string, more ...string) []message {
	return mustRead(traced("received", sip(testToken, firstLine, more...)))
}

func sent(firstLine string) []message {
	return mustRead(traced("sent", sip(testToken, firstLine)))
}

// gotFromOtherCall returns a trace with a message whose Call-ID starts with another token.
func gotFromOtherCall(token, firstLine string) []message {
	return mustRead(traced("received", sip(token, firstLine)))
}

func TestTheTraceIsReadInItsOrder(t *testing.T) {
	trace := traced("received", sip(testToken, invite)) + traced("sent", sip(testToken, busyHere)) +
		strings.ReplaceAll(traced("received", "ACK sip:callee@lab SIP/2.0\n\n"), "\n", "\r\n")
	var order []string
	for _, m := range mustRead(trace) {
		order = append(order, fmt.Sprint(m.name(), " ", m.received))
	}
	if want := []string{"INVITE true", "486 false", "ACK true"}; !slices.Equal(order, want) {
		t.Errorf("messages = %q, want %q", order, want)
	}
	if at := mustRead(trace)[0].at; !at.Equal(time.Date(2026, 12, 16, 15, 0, 0, 0, time.Local)) {
		t.Errorf("the time is %v", at)
	}
	if len(mustRead("")) != 0 {
		t.Error("an empty trace has messages")
	}
}

func TestATimeThatCannotBeReadIsNamed(t *testing.T) {
	for _, unreadable := range []string{"2026-12-16 15:00:00.000000", "yesterday", ""} {
		trace := traced("received", sip(testToken, invite)) + tracedAt(unreadable, "sent", sip(testToken, busyHere))
		messages, err := readTrace(trace)
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(unreadable)) || messages != nil {
			t.Errorf("messages = %v, error = %v, want one that names %q", messages, err, unreadable)
		}
	}
}

func TestTheCallIsKnownByTheWholeToken(t *testing.T) {
	for id, want := range map[string]bool{
		"Call-ID: " + testToken + "-1@x":   true,
		"i:" + testToken + "-1@x":          true,
		"Call-ID: x" + testToken + "-1@x":  false,
		"Call-ID: " + testToken + "0-1@x":  false,
		"X-Call-ID: " + testToken + "-1@x": false,
	} {
		m := message{text: invite + "\r\n" + id + "\r\n\r\nCall-ID: " + testToken + "-1@body"}
		if m.belongsTo(testToken) != want {
			t.Errorf("%s: belongs to the call = %v, want %v", id, !want, want)
		}
	}
}

func TestEveryFormOfAViaIsRead(t *testing.T) {
	const entry = "SIP/2.0/UDP robotelos-ims-as:5090;branch=z9"
	for _, lines := range []string{"Via: " + entry, "v: " + entry, "VIA:" + entry, "Via:\r\n " + entry} {
		m := message{text: sip(testToken, invite, lines)}
		if found := m.vias(); !slices.Equal(found, []string{entry}) {
			t.Errorf("%q: Via entries = %q", lines, found)
		}
	}
	m := message{text: sip(testToken, invite, coreVia+", "+entry, ourVia2)}
	if found := m.vias(); len(found) != 3 || found[1] != entry {
		t.Errorf("Via entries = %q, want three and ours in the middle", found)
	}
}
