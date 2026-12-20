//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"net"
	"net/netip"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// A UDP-only phone subscribes to its own registration event. The first NOTIFY is larger than the limit of the P-CSCF, and the
// phone must still receive it over UDP (robotelos/robotelos#759). Without the lab patch the P-CSCF switches it to TCP, the
// connection is refused, and the phone receives no NOTIFY.
//
// It is a subscriber of its own. Its place comes after the one of TestRegistrationThroughTheICSCF, so the IMSI, the number
// and the port of its phone are its own too.
func TestRegistrationEventOverUDP(t *testing.T) {
	live.usedBy(t.Name())
	phone := newSubscriber(profile{name: "reg-event"}, live.plmn, len(live.profiles)+1)
	if _, err := live.addSubscriber(t.Context(), phone); err != nil {
		t.Fatal(err)
	}
	route, err := live.register(t.Context(), phone, live.throughPCSCF())
	if err != nil {
		t.Fatal(err)
	}
	address, err := netip.ParseAddrPort(net.JoinHostPort(live.runnerIP, strconv.Itoa(phone.port)))
	if err != nil {
		t.Fatalf("address of the phone: %v", err)
	}
	identity := phone.imsi + "@" + live.domain
	// Without -t SIPp uses UDP only.
	subscriber, err := live.startPhone(t.Context(), "reg-event-"+phone.name, filepath.Join(scenarios, "uac-reg-event.xml"),
		phone.port, "-key", "impu", identity, "-key", "imsi", phone.imsi, "-key", "service_route", route, live.pcscf())
	if err != nil {
		t.Fatal(err)
	}
	defer subscriber.kill()
	// A look at the time of the scenario: no process listens on TCP at the phone address. SIPp may already have ended, so this does not prove the phone was UDP-only; the NOTIFY arriving over UDP and the negative control are the evidence.
	if err := checkUDPOnly(address.String(), listeners(address)); err != nil {
		t.Fatal(err)
	}
	waited := subscriber.wait(30 * time.Second)
	messages, err := subscriber.messages()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkRegistrationEvent(messages, "sip:"+identity); err != nil {
		t.Fatalf("%v (SIPp: %v), see %s", err, waited, subscriber.trace)
	}
	if waited != nil {
		t.Fatalf("the phone did not complete its scenario: %v, see %s", waited, subscriber.trace)
	}
}
