// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"net"
	"net/url"
	"strings"
)

// address is a Robotelos address split into what the allow-list compares.
type address struct {
	tls        bool // https or wss; a bare host:port (gRPC) has no scheme and is not tls here
	schemeless bool
	host, port string
}

func parseAddress(raw string) (address, bool) {
	if !strings.Contains(raw, "://") {
		h, p, err := net.SplitHostPort(raw)
		if err != nil || h == "" {
			return address{}, false
		}
		return address{schemeless: true, host: strings.ToLower(h), port: p}, true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return address{}, false
	}
	switch u.Scheme {
	case "http", "ws":
	case "https", "wss":
	default:
		return address{}, false
	}
	return address{tls: u.Scheme == "https" || u.Scheme == "wss", host: strings.ToLower(u.Hostname()), port: u.Port()}, true
}

// URLAllowed reports whether the address a request names is on the allow-list. Robotelos is
// reached over http, ws, or gRPC (a bare host:port), so http and ws count as the same
// security level, as do https and wss; a bare host:port matches either. An entry matches
// the same host. An entry with a port matches only that port; an entry without one matches
// any port on that host, for a server that picks a free port.
func URLAllowed(raw string, allowed []string) bool {
	u, ok := parseAddress(raw)
	if !ok {
		return false
	}
	for _, a := range allowed {
		v, ok := parseAddress(a)
		if !ok || v.host != u.host || (v.port != "" && v.port != u.port) {
			continue
		}
		if v.schemeless || u.schemeless || v.tls == u.tls {
			return true
		}
	}
	return false
}
