// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

const (
	coreIP   = "172.22.0.20"
	serverIP = "172.22.0.22"
)

// udpPacket returns an IPv4 packet from the core to our server, without any other header than the needed ones.
func udpPacket(text string) []byte {
	packet := make([]byte, 28, 28+len(text))
	packet[0], packet[9] = 0x45, 17
	copy(packet[12:], netip.MustParseAddr(coreIP).AsSlice())
	copy(packet[16:], netip.MustParseAddr(serverIP).AsSlice())
	binary.BigEndian.PutUint16(packet[22:], 5090)
	return append(packet, text...)
}

// changed returns the packet with other bytes at this place.
func changed(packet []byte, at int, bytes ...byte) []byte {
	return slices.Replace(slices.Clone(packet), at, at+len(bytes), bytes...)
}

func callWithPackets(packets ...[]byte) call {
	c := call{token: testToken}
	for _, packet := range packets {
		if d, ok := readDatagram(packet, serverPort); ok {
			c.captured = append(c.captured, d)
		}
	}
	return c
}

func TestAnInviteFromTheCoreShowsThatItAsked(t *testing.T) {
	ofThisCall, ofAnother := udpPacket(sip(testToken, invite)), udpPacket(sip("other", invite))
	longHeader := slices.Insert(changed(ofThisCall, 0, 0x46), 20, 1, 1, 1, 1)
	for name, c := range map[string]call{
		"after another call": callWithPackets(ofAnother, ofThisCall),
		"first fragment":     callWithPackets(changed(ofThisCall, 6, 0x20, 0)),
		"IP header options":  callWithPackets(longHeader),
	} {
		if err := c.coreAsked(coreIP, serverIP); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	wantProblem(t, callWithPackets(ofAnother).coreAsked(coreIP, serverIP), serverNotAsked, "only an INVITE of another call")

	beforeCallID, _, _ := strings.Cut(sip(testToken, invite), "Call-ID")
	cut := callWithPackets(changed(udpPacket(beforeCallID), 6, 0x20, 0))
	wantProblem(t, cut.coreAsked(coreIP, serverIP), proofMissing, "first fragment")
}

func TestABrokenCaptureShowsNothing(t *testing.T) {
	c := callWithPackets(udpPacket(sip(testToken, invite)))
	c.captureFailure = problem(proofMissing, "the capture failed")
	wantProblem(t, c.coreAsked(coreIP, serverIP), proofMissing, "the capture failed")
}

func TestOtherPacketsDoNotShowThatTheCoreAsked(t *testing.T) {
	packet := udpPacket(sip(testToken, invite))
	for name, other := range map[string][]byte{
		"nothing": nil, "short": packet[:27], "another method": udpPacket(sip(testToken, ack)),
		"a later fragment": changed(packet, 6, 0, 185), "another port": changed(packet, 22, 0x13, 0xe3),
		"TCP": changed(packet, 9, 6), "IPv6": changed(packet, 0, 0x65),
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, callWithPackets(other).coreAsked(coreIP, serverIP), serverNotAsked, "no INVITE from 172.22.0.20 to 172.22.0.22")
		})
	}
	const another = "172.22.0.18"
	wantProblem(t, callWithPackets(packet).coreAsked(another, serverIP), serverNotAsked, "no INVITE from 172.22.0.18")
	wantProblem(t, callWithPackets(packet).coreAsked(coreIP, another), serverNotAsked, "to 172.22.0.18")
}

func TestADatagramIsKeptAsText(t *testing.T) {
	d, _ := readDatagram(changed(udpPacket("INVITE sip:x SIP/2.0\r\n"), 6, 0x20, 0), serverPort)
	if want := "172.22.0.20 -> 172.22.0.22 (first fragment)\nINVITE sip:x SIP/2.0\r\n\n"; d.String() != want {
		t.Errorf("text = %q, want %q", d, want)
	}
}
