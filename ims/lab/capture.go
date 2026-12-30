// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
)

// datagram is a UDP packet that the lab saw on its network. A server that is stopped or paused counts nothing, so only such
// a packet shows that the core asked it.
type datagram struct {
	from, to netip.Addr
	cut      bool // the first fragment of a longer datagram
	message  message
}

// String is what the directory of the run keeps.
func (d datagram) String() string {
	cut := ""
	if d.cut {
		cut = " (first fragment)"
	}
	return fmt.Sprintf("%v -> %v%s\n%s\n", d.from, d.to, cut, d.message.text)
}

// readDatagram reads an IPv4 packet. It returns false for anything else than UDP to this port. A later fragment has no port,
// so it is left out too.
func readDatagram(packet []byte, port string) (datagram, bool) {
	const udp, headerLength, moreFragments, fragmentOffset = 17, 8, 0x2000, 0x1fff
	if len(packet) < 20 || packet[0]>>4 != 4 || packet[9] != udp {
		return datagram{}, false
	}
	start := int(packet[0]&0x0f) * 4
	fragment := binary.BigEndian.Uint16(packet[6:])
	if fragment&fragmentOffset != 0 || len(packet) < start+headerLength ||
		strconv.Itoa(int(binary.BigEndian.Uint16(packet[start+2:]))) != port {
		return datagram{}, false
	}
	return datagram{
		from: netip.AddrFrom4([4]byte(packet[12:16])), to: netip.AddrFrom4([4]byte(packet[16:20])),
		cut: fragment&moreFragments != 0, message: message{received: true, text: string(packet[start+headerLength:])},
	}, true
}

// coreAsked checks that the core sent the INVITE of this call to the address of our server. A capture that broke is no proof,
// also when it still saw that INVITE.
func (c call) coreAsked(core, server string) error {
	if c.captureFailure != nil {
		return c.captureFailure
	}
	var invites []datagram
	for _, d := range c.captured {
		if d.from.String() == core && d.to.String() == server && d.message.name() == "INVITE" {
			invites = append(invites, d)
		}
	}
	withoutCallID := func(d datagram) bool { return d.cut && len(d.message.values(callIDNames...)) == 0 }
	switch {
	case slices.ContainsFunc(invites, func(d datagram) bool { return d.message.belongsTo(c.token) }):
		return nil
	case len(invites) == 0:
		return c.problem(serverNotAsked, "the core sent no INVITE from %s to %s", core, server)
	case slices.ContainsFunc(invites, withoutCallID):
		return c.problem(proofMissing, "the first fragment of an INVITE from the core does not hold its Call-ID")
	}
	return c.problem(serverNotAsked, "the core sent only an INVITE of another call")
}
