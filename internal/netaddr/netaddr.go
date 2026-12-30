// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package netaddr answers questions about listen and dial addresses that
// decide whether bearer tokens may travel without TLS.
package netaddr

import (
	"fmt"
	"net"
)

// IsLoopback reports whether a host:port address names only the local machine.
// An empty host (":8787") listens on every interface and is not loopback.
func IsLoopback(address string) (bool, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false, fmt.Errorf("address must be host:port: %w", err)
	}
	if host == "localhost" {
		return true, nil
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback(), nil
}
