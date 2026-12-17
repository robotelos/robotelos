// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var socketLink = regexp.MustCompile(`^socket:\[(\d+)\]$`)

// waitForListener returns when the phone itself listens on the address. Another program there would take the call, and the
// trace of the phone would stay empty. It only looks and never connects, because SIPp would take that for a call.
//
// listening and own return inode numbers of sockets: of the listeners on the address, and of the phone.
func waitForListener(address string, listening, own func() []string, ended func() error) error {
	const limit = 5 * time.Second
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		found, phone := listening(), own()
		if slices.ContainsFunc(found, func(inode string) bool { return slices.Contains(phone, inode) }) {
			return nil
		}
		if err := ended(); err != nil {
			return problem(phoneNotReady, "the phone of the callee did not listen on %s: %v", address, err)
		}
		if len(found) > 0 {
			return problem(phoneNotReady, "another process listens on %s, not the phone of the callee", address)
		}
		if time.Since(start) >= limit {
			return problem(phoneNotReady, "the phone of the callee did not listen on %s within %v", address, limit)
		}
	}
}

// listenerInodes reads the text of /proc/net/tcp and /proc/net/tcp6. It returns the sockets that listen on this address or
// on all addresses.
func listenerInodes(table string, address netip.AddrPort) []string {
	const listen = "0A"
	var inodes []string
	for line := range strings.Lines(table) {
		fields := strings.Fields(line)
		if len(fields) < 10 || fields[3] != listen {
			continue
		}
		local, ok := socketAddress(fields[1])
		if ok && local.Port() == address.Port() && (local.Addr() == address.Addr() || local.Addr().IsUnspecified()) {
			inodes = append(inodes, fields[9])
		}
	}
	return inodes
}

// socketAddress reads an address like 120016AC:13EB. The kernel writes it in words of 32 bits in the order of the machine.
func socketAddress(text string) (netip.AddrPort, bool) {
	host, port, _ := strings.Cut(text, ":")
	raw, err := hex.DecodeString(host)
	number, portErr := strconv.ParseUint(port, 16, 16)
	if err != nil || portErr != nil || len(raw)%4 != 0 {
		return netip.AddrPort{}, false
	}
	for word := range slices.Chunk(raw, 4) {
		binary.NativeEndian.PutUint32(word, binary.BigEndian.Uint32(word))
	}
	address, ok := netip.AddrFromSlice(raw)
	return netip.AddrPortFrom(address.Unmap(), uint16(number)), ok
}

// socketInodes picks the sockets from the links in /proc/<pid>/fd.
func socketInodes(links []string) []string {
	var inodes []string
	for _, link := range links {
		if found := socketLink.FindStringSubmatch(link); found != nil {
			inodes = append(inodes, found[1])
		}
	}
	return inodes
}
