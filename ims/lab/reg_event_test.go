// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"fmt"
	"strings"
	"testing"
)

const regIdentity = "sip:001010000000008@ims.lab"

// reginfo is a body as the S-CSCF of the lab writes it (RFC 3680), padded so that the NOTIFY is larger than the limit.
func reginfo(aor, state, contactState string) string {
	return `<?xml version="1.0"?>` + "\n" +
		`<reginfo xmlns="urn:ietf:params:xml:ns:reginfo" version="0" state="full">` + "\n" +
		`<registration aor="sip:5550108@ims.lab" id="0xaa" state="active">` +
		`<contact state="active" event="registered" id="0xa1"><uri>sip:001010000000008@172.22.0.18:5099</uri></contact>` +
		"</registration>\n" +
		`<registration aor="` + aor + `" id="0xbb" state="` + state + `">` +
		`<contact state="` + contactState + `" event="registered" id="0xb1" expires="3240">` +
		`<uri>sip:001010000000008@172.22.0.18:5099</uri>` +
		"<unknown-param name=\"+sip.instance\">" + strings.Repeat("x", 900) + "</unknown-param></contact>" +
		"</registration>\n</reginfo>\n"
}

func notify(body string) string {
	return strings.Join([]string{
		"NOTIFY sip:001010000000008@172.22.0.18:5099 SIP/2.0", "Event: reg", "Content-Type: application/reginfo+xml",
		"Subscription-State: active;expires=3600", "CSeq: 1 NOTIFY", fmt.Sprintf("Content-Length: %d", len(body)), "", body,
	}, "\r\n")
}

const subscribed = "SIP/2.0 200 Subscription to REG saved\r\nCSeq: 1 SUBSCRIBE\r\nContent-Length: 0\r\n\r\n"

// receivedOver writes a received message as SIPp does, with the transport and the length of the datagram.
func receivedOver(transport, text string) string {
	return fmt.Sprintf("%s 2026-12-18T10:00:00.000000\n%s message received [%d] bytes:\n\n%s\n",
		strings.Repeat("-", 47), transport, len(text), text)
}

func TestTheTraceKeepsTransportAndSize(t *testing.T) {
	text := notify(reginfo(regIdentity, "active", "active"))
	messages := mustRead(receivedOver("UDP", text))
	if len(messages) != 1 || messages[0].transport != "UDP" || messages[0].size != len(text) {
		t.Fatalf("messages = %+v, want one UDP message of %d bytes", messages, len(text))
	}
}

func TestCheckRegistrationEvent(t *testing.T) {
	large := notify(reginfo(regIdentity, "active", "active"))
	if len(large) <= udpLimit {
		t.Fatalf("the NOTIFY of the test has %d bytes, the limit is %d", len(large), udpLimit)
	}
	ok := receivedOver("UDP", subscribed) + receivedOver("UDP", large)
	for _, c := range []struct{ name, trace, problem string }{
		{"a large NOTIFY over UDP", ok, ""},
		{"no answer to the SUBSCRIBE", receivedOver("UDP", large), "no 200 to its SUBSCRIBE"},
		{"no NOTIFY", receivedOver("UDP", subscribed), "received no NOTIFY"},
		{
			"a NOTIFY over TCP", receivedOver("UDP", subscribed) + receivedOver("TCP", large),
			"over TCP, not UDP",
		},
		{
			"a NOTIFY within the limit", receivedOver("UDP", subscribed) +
				receivedOver("UDP", notify(`<reginfo xmlns="urn:ietf:params:xml:ns:reginfo"/>`)),
			"not larger than 1300",
		},
		{"no event", receivedOver("UDP", subscribed) +
			receivedOver("UDP", strings.Replace(large, "Event: reg\r\n", "", 1)), "the event \"\""},
		{"another event", receivedOver("UDP", subscribed) +
			receivedOver("UDP", strings.Replace(large, "Event: reg", "Event: presence", 1)), "the event \"presence\""},
		{
			"another body", receivedOver("UDP", subscribed) +
				receivedOver("UDP", strings.Replace(large, "application/reginfo+xml", "text/plain", 1)),
			"the body \"text/plain\"",
		},
		{
			"another identity", receivedOver("UDP", subscribed) +
				receivedOver("UDP", notify(reginfo("sip:001010000000009@ims.lab", "active", "active"))),
			"does not name " + regIdentity + " as active",
		},
		{
			"a terminated registration", receivedOver("UDP", subscribed) +
				receivedOver("UDP", notify(reginfo(regIdentity, "terminated", "terminated"))),
			"does not name " + regIdentity + " as active",
		},
		{
			"no active contact", receivedOver("UDP", subscribed) +
				receivedOver("UDP", notify(reginfo(regIdentity, "active", "terminated"))),
			"does not name " + regIdentity + " as active",
		},
		{"a body that is no XML", receivedOver("UDP", subscribed) +
			receivedOver("UDP", notify("<reginfo"+strings.Repeat("x", 1400))), "read the registration state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := checkRegistrationEvent(mustRead(c.trace), regIdentity)
			switch {
			case c.problem == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)):
				t.Fatalf("error = %v, want one with %q", err, c.problem)
			}
		})
	}
}

func TestCheckUDPOnly(t *testing.T) {
	if err := checkUDPOnly("172.22.0.18:5099", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	err := checkUDPOnly("172.22.0.18:5099", []string{"4711"})
	if err == nil || !strings.Contains(err.Error(), "listens on TCP 172.22.0.18:5099") {
		t.Fatalf("error = %v", err)
	}
}
