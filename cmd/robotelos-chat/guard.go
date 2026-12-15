// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"github.com/robotelos/robotelos/protocol/client/dial"
)

// checkTarget refuses a server address the bearer token must not go to. It runs before the token is read and
// before anything is dialed:
//
//   - grpc has no TLS here, so its address must be host:port with a loopback host;
//   - sse needs http or https, and http only to a loopback host;
//   - ws needs ws or wss, and ws only to a loopback host.
//
// Loopback is an IP literal in 127.0.0.0/8 or ::1 (also IPv4-mapped) or the name localhost. No name is resolved: a
// name that resolves to loopback today may not tomorrow. User information in a URL is refused. The error names the
// host at most, never the whole address, which could carry a secret.
func checkTarget(transportName, target string) error {
	if transportName == dial.GRPC {
		host, port, err := net.SplitHostPort(target)
		if err != nil || !isPort(port) {
			return errors.New("the grpc address must be host:port, with no scheme")
		}
		return needLoopback(host, "gRPC has no TLS here")
	}
	secure, plain := "https", "http"
	if transportName == dial.WebSocket {
		secure, plain = "wss", "ws"
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != secure && u.Scheme != plain) {
		// The parse error is not wrapped: it quotes the whole address.
		return fmt.Errorf("the %s address must be a %s or %s URL", transportName, plain, secure)
	}
	if u.User != nil {
		return fmt.Errorf("the %s address must not carry user information; the token comes from ROBOTELOS_TOKEN", transportName)
	}
	if u.Scheme == secure {
		if u.Hostname() == "" {
			return fmt.Errorf("the %s address has no host", transportName)
		}
		return nil
	}
	return needLoopback(u.Hostname(), plain+" is not encrypted; use "+secure)
}

// needLoopback refuses host unless it is a loopback IP literal or localhost; why says what makes the transport unsafe.
func needLoopback(host, why string) error {
	if host == "" {
		return errors.New("the address has no host")
	}
	if isLoopback(host) {
		return nil
	}
	return fmt.Errorf("refusing to send the token in the clear to %s: %s, so only a loopback host (127.0.0.0/8, ::1, localhost) is allowed", nameOf(host), why)
}

// nameOf quotes host when it is made only of the characters of a host name or an IP address. Anything else, such as
// a word before an @ that may be a secret, is not echoed.
func nameOf(host string) string {
	for _, r := range host {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '-' && r != ':' {
			return "that host"
		}
	}
	return fmt.Sprintf("%q", host)
}

// isPort reports whether s is a non-empty string of decimal digits.
func isPort(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// isLoopback reports whether host is an IP literal in 127.0.0.0/8 or ::1 (also IPv4-mapped) or the name localhost.
// It never resolves a name.
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.Unmap().IsLoopback()
}
