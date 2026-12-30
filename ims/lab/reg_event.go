// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// udpLimit is udp_mtu of the P-CSCF in the lab. Upstream it switches every larger request to TCP; the lab patch keeps
// in-dialog requests on UDP (robotelos/robotelos#759).
const udpLimit = 1300

// registrationState is the body of a NOTIFY of the registration event (RFC 3680), as far as the check reads it.
type registrationState struct {
	Registrations []struct {
		AOR      string              `xml:"aor,attr"`
		State    string              `xml:"state,attr"`
		Contacts []registeredContact `xml:"contact"`
	} `xml:"registration"`
}

type registeredContact struct {
	State string `xml:"state,attr"`
}

// checkRegistrationEvent checks the trace of a UDP phone that subscribed to its own registration event: the core accepted
// the SUBSCRIBE, and the first NOTIFY came over UDP, larger than the limit of the P-CSCF, with a body that names the identity
// as registered with an active contact. Only a NOTIFY above the limit proves that the core keeps such a request on UDP.
func checkRegistrationEvent(phone []message, identity string) error {
	accepted := slices.ContainsFunc(phone, func(m message) bool {
		return m.received && m.name() == "200" &&
			slices.ContainsFunc(m.values("cseq"), func(v string) bool { return strings.HasSuffix(v, " SUBSCRIBE") })
	})
	if !accepted {
		return fmt.Errorf("the phone received no 200 to its SUBSCRIBE, but %s", receivedNames(phone))
	}
	at := slices.IndexFunc(phone, func(m message) bool { return m.received && m.name() == "NOTIFY" })
	if at < 0 {
		return fmt.Errorf("the phone received no NOTIFY, but %s", receivedNames(phone))
	}
	notify := phone[at]
	if notify.transport != "UDP" {
		return fmt.Errorf("the NOTIFY came over %s, not UDP", notify.transport)
	}
	if notify.size <= udpLimit {
		return fmt.Errorf("the NOTIFY has %d bytes, not larger than %d, so it proves nothing about the limit", notify.size, udpLimit)
	}
	if event := mainValue(notify.values("event", "o")); event != "reg" {
		return fmt.Errorf("the NOTIFY is of the event %q, not reg", event)
	}
	if kind := mainValue(notify.values("content-type", "c")); kind != "application/reginfo+xml" {
		return fmt.Errorf("the NOTIFY has the body %q, not application/reginfo+xml", kind)
	}
	parts := emptyLine.Split(notify.text, 2)
	var state registrationState
	if err := xml.Unmarshal([]byte(parts[len(parts)-1]), &state); err != nil {
		return fmt.Errorf("read the registration state in the NOTIFY: %w", err)
	}
	active := func(c registeredContact) bool { return c.State == "active" }
	for _, r := range state.Registrations {
		if r.AOR == identity && r.State == "active" && slices.ContainsFunc(r.Contacts, active) {
			return nil
		}
	}
	return fmt.Errorf("the NOTIFY does not name %s as active with an active contact", identity)
}

// mainValue is the first value without its parameters, in lower case.
func mainValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	value, _, _ := strings.Cut(values[0], ";")
	return strings.ToLower(strings.TrimSpace(value))
}

// checkUDPOnly says whether the phone has no TCP listener at its address, so the core cannot switch to TCP for it. listening
// are the sockets that listen there.
func checkUDPOnly(address string, listening []string) error {
	if len(listening) > 0 {
		return errors.New("a process listens on TCP " + address + ", so the phone is not UDP-only")
	}
	return nil
}
