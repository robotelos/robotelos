// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpclient is the only place that calls an MCP server of a customer (docs/architecture/mcp-servers-slice.md).
// A server URL is text a member of an account typed, so a call to it is a server side request: this package keeps
// it away from the network of the platform (the Policy), bounds what a server can make it wait for or read, and
// keeps the credential of the server inside. The SDK types stay in this package.
package mcpclient

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

var (
	// ErrBlockedAddress means the address is not one the platform may call.
	ErrBlockedAddress = errors.New("the address is not allowed")
	// ErrInvalidURL means the server URL is not one the platform may call.
	ErrInvalidURL = errors.New("the server URL is not allowed")
)

const maxURLLength = 2048

// Policy says which servers may be called. The zero value is the default: https only, and no address that is not
// public. An operator opens plain http (AllowHTTP) and ranges (Allow) for a development setup or a private
// network; neither is a setting of an account.
type Policy struct {
	AllowHTTP bool
	Allow     []netip.Prefix
}

// ParsePolicy reads the operator setting: a comma separated list of addresses, CIDR ranges and the word
// localhost (the loopback of both families). It refuses an entry it cannot read, so a typo fails at startup
// instead of silently opening or closing a range.
func ParsePolicy(allowHTTP bool, list string) (Policy, error) {
	policy := Policy{AllowHTTP: allowHTTP}
	if strings.TrimSpace(list) == "" {
		return policy, nil
	}
	for entry := range strings.SplitSeq(list, ",") {
		entry = strings.TrimSpace(entry)
		switch {
		case entry == "":
			return Policy{}, errors.New("an entry of the egress allow list is empty")
		case strings.EqualFold(entry, "localhost"):
			policy.Allow = append(policy.Allow, netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"))
		case strings.Contains(entry, "/"):
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				return Policy{}, fmt.Errorf("egress allow list entry %q: %w", entry, err)
			}
			policy.Allow = append(policy.Allow, prefix.Masked())
		default:
			addr, err := netip.ParseAddr(entry)
			if err != nil {
				return Policy{}, fmt.Errorf("egress allow list entry %q: %w", entry, err)
			}
			policy.Allow = append(policy.Allow, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
		}
	}
	return policy, nil
}

// blocked are the ranges that are not public and that the standard library does not name.
var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, with the broadcast address
	netip.MustParsePrefix("::/8"),            // reserved, with the deprecated IPv4 compatible addresses
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64: reaches an IPv4 address behind the guard
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
}

// CheckIP refuses an address the platform may not call. An IPv4 address inside an IPv6 one is judged as the
// IPv4 address.
func (p Policy) CheckIP(addr netip.Addr) error {
	addr = addr.Unmap()
	for _, prefix := range p.Allow {
		if prefix.Contains(addr) {
			return nil
		}
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() || !addr.IsValid() {
		return fmt.Errorf("%w: %s", ErrBlockedAddress, addr)
	}
	for _, prefix := range blocked {
		if prefix.Contains(addr) {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, addr)
		}
	}
	return nil
}

// CheckURL refuses a URL before any connection is made. A host name is judged again, on the address it
// resolves to, when the connection is opened (dialControl); an address in the URL is judged here too.
func (p Policy) CheckURL(raw string) error {
	if len(raw) > maxURLLength {
		return fmt.Errorf("%w: it is longer than %d characters", ErrInvalidURL, maxURLLength)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: it cannot be read", ErrInvalidURL)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && p.AllowHTTP:
	case u.Scheme == "http":
		return fmt.Errorf("%w: it must use https", ErrInvalidURL)
	default:
		return fmt.Errorf("%w: the scheme %q is not http or https", ErrInvalidURL, u.Scheme)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("%w: it has no host", ErrInvalidURL)
	}
	if u.User != nil {
		return fmt.Errorf("%w: it must not carry credentials; give them as the authentication of the server", ErrInvalidURL)
	}
	if port := u.Port(); port == "0" {
		return fmt.Errorf("%w: port 0", ErrInvalidURL)
	}
	if addr, err := netip.ParseAddr(u.Hostname()); err == nil {
		return p.CheckIP(addr)
	}
	return nil
}

// dialControl is the Control function of the dialer: it runs on the address a connection is about to be opened
// to, after the name was resolved, so a name that resolves to a private address, a name that changes between
// two lookups (DNS rebinding) and a redirect to such a name are all refused where it counts.
func (p Policy) dialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrBlockedAddress, address)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrBlockedAddress, address)
	}
	return p.CheckIP(addr)
}
