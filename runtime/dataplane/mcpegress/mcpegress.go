// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpegress holds the outbound rules of the engine's tool calls (robotelos/robotelos#470): the explicit list of
// MCP servers the engine may call. Nothing listed means nothing is called, not even a public address, which is
// stricter than the control plane's policy. A target is an origin, scheme, host and port; a URL is called only when
// its origin is one of them.
//
// The contract for the caller: Rules.Check must run on EVERY outgoing HTTP request (in the RoundTrip of the client's
// transport), not only on the server URL a release names, and the request must also have the same origin as that
// server URL. The SDK's SSE transport takes the address it posts messages to from the server, without a same-origin
// check, so a check of the configured URL alone would let a server send the engine elsewhere.
//
// This package judges names and origins only. The addresses a name resolves to are judged when the connection is
// opened, by the policy of runtime/internal/mcpclient; the private ranges for that policy are carried here as
// text (Ranges) and only their grammar is checked, so there is one copy of the address check.
//
// The engine reads them at start and refuses a bad setting; with targets it gates every request of its MCP client with
// Rules.Gate (runtime/dataplane/engine_mcp.go).
package mcpegress

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// ErrRefused means the URL or the setting is not one the engine may call.
var ErrRefused = errors.New("the MCP target is not allowed")

// Rules are the engine's outbound rules for MCP calls. The zero value refuses every URL.
type Rules struct {
	targets   map[string]struct{} // normalised origins: scheme://host:port
	allowHTTP bool
	ranges    string
}

// Parse reads the operator settings: targets, a comma separated list of origins such as https://mcp.example.com or
// https://mcp.example.com:8443 (http:// only with allowHTTP); and ranges, the comma separated private addresses, CIDR
// ranges and the word localhost that the connection may reach. An entry that is not exactly an origin is refused, so
// a typo fails at start instead of silently opening or closing a target. Ranges or allowHTTP without a target are
// refused too: they would open nothing.
func Parse(targets string, allowHTTP bool, ranges string) (Rules, error) {
	r := Rules{allowHTTP: allowHTTP}
	if strings.TrimSpace(targets) == "" {
		if allowHTTP || strings.TrimSpace(ranges) != "" {
			return Rules{}, errors.New("plain http and egress ranges need at least one MCP target")
		}
		return Rules{}, nil
	}
	r.targets = map[string]struct{}{}
	for entry := range strings.SplitSeq(targets, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return Rules{}, errors.New("an entry of the MCP target list is empty")
		}
		origin, err := parseTarget(entry, allowHTTP)
		if err != nil {
			return Rules{}, fmt.Errorf("MCP target %q: %w", entry, err)
		}
		r.targets[origin] = struct{}{}
	}
	list, err := parseRanges(ranges)
	if err != nil {
		return Rules{}, err
	}
	r.ranges = list
	return r, nil
}

// parseTarget returns the normalised origin of one target entry.
func parseTarget(entry string, allowHTTP bool) (string, error) {
	if strings.ContainsAny(entry, "?#") {
		return "", errors.New("it must be an origin, without a query or a fragment")
	}
	u, err := url.Parse(entry)
	if err != nil {
		return "", errors.New("it cannot be read")
	}
	if u.Path != "" && u.Path != "/" || u.RawPath != "" {
		return "", errors.New("it must be an origin, without a path")
	}
	return origin(u, allowHTTP)
}

// origin returns scheme://host:port of u, lower case and with the default port filled in, or an error when u is not
// a URL the engine may call: another scheme, credentials, a host that is not a plain ASCII name or an address.
func origin(u *url.URL, allowHTTP bool) (string, error) {
	scheme := strings.ToLower(u.Scheme)
	var port string
	switch {
	case scheme == "https":
		port = "443"
	case scheme == "http" && allowHTTP:
		port = "80"
	case scheme == "http":
		return "", errors.New("it must use https")
	default:
		return "", fmt.Errorf("the scheme %q is not https", u.Scheme)
	}
	if u.Opaque != "" {
		return "", errors.New("it has no host")
	}
	if u.User != nil {
		return "", errors.New("it must not carry credentials")
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("its port is empty")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
			return "", fmt.Errorf("the port %q is not 1 to 65535", p)
		}
		port = p
	}
	host, err := normalHost(u.Hostname())
	if err != nil {
		return "", err
	}
	return scheme + "://" + net.JoinHostPort(host, port), nil
}

// normalHost returns the host in lower case, an address in its canonical form. A name is ASCII letters, digits and
// hyphens in non-empty labels: no wildcard, no trailing dot and no other spelling that resolves like a listed name.
func normalHost(host string) (string, error) {
	if host == "" {
		return "", errors.New("it has no host")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Zone() != "" {
			return "", errors.New("its address has a zone")
		}
		return addr.String(), nil
	}
	host = strings.ToLower(host)
	for label := range strings.SplitSeq(host, ".") {
		if label == "" {
			return "", fmt.Errorf("the host %q has an empty label or a trailing dot", host)
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return "", fmt.Errorf("the host %q is not a plain ASCII name", host)
			}
		}
	}
	return host, nil
}

// parseRanges checks the grammar of the egress ranges (addresses, CIDR ranges and localhost) and returns them as one
// comma separated text without spaces.
func parseRanges(list string) (string, error) {
	if strings.TrimSpace(list) == "" {
		return "", nil
	}
	var entries []string
	for entry := range strings.SplitSeq(list, ",") {
		entry = strings.TrimSpace(entry)
		var err error
		switch {
		case entry == "":
			return "", errors.New("an entry of the egress allow list is empty")
		case strings.EqualFold(entry, "localhost"):
		case strings.Contains(entry, "/"):
			_, err = netip.ParsePrefix(entry)
		default:
			var addr netip.Addr
			if addr, err = netip.ParseAddr(entry); err == nil && addr.Zone() != "" {
				err = errors.New("an address with a zone")
			}
		}
		if err != nil {
			return "", fmt.Errorf("egress allow list entry %q: %w", entry, err)
		}
		entries = append(entries, entry)
	}
	return strings.Join(entries, ","), nil
}

// Check refuses a URL whose origin is not a listed target. The caller runs it on every outgoing request.
func (r Rules) Check(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("%w: no URL", ErrRefused)
	}
	if len(r.targets) == 0 {
		return fmt.Errorf("%w: no MCP target is listed", ErrRefused)
	}
	o, err := origin(u, r.allowHTTP)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	if _, ok := r.targets[o]; !ok {
		return fmt.Errorf("%w: %s is not a listed MCP target", ErrRefused, o)
	}
	return nil
}

// CheckURL parses raw and judges it with Check.
func (r Rules) CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: the URL cannot be read", ErrRefused)
	}
	return r.Check(u)
}

// Empty reports whether no target is listed, so that every call is refused.
func (r Rules) Empty() bool { return len(r.targets) == 0 }

// AllowHTTP reports whether plain http targets may be listed and called.
func (r Rules) AllowHTTP() bool { return r.allowHTTP }

// Ranges is the checked list of private addresses and ranges a connection may reach, for the dial-time address
// policy of the MCP client (mcpclient.ParsePolicy); empty means public addresses only.
func (r Rules) Ranges() string { return r.ranges }

// SameOrigin reports whether a and b have the same origin: scheme, host and port, normalised as the targets are (lower
// case, the default port filled in). A URL that is not one the engine could call has no origin and matches nothing.
func SameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	oa, err := origin(a, true)
	if err != nil {
		return false
	}
	ob, err := origin(b, true)
	return err == nil && oa == ob
}

// Gate judges one outgoing request of a call to server (the URL a release names): its origin must be a listed target
// and the origin of server. It has the shape of mcpclient.RequestGate, which runs it on every request before anything is
// written, so a message address an SSE server names on another origin, listed or not, is refused.
func (r Rules) Gate(server *url.URL, request *http.Request) error {
	if request == nil {
		return fmt.Errorf("%w: no request", ErrRefused)
	}
	if err := r.Check(request.URL); err != nil {
		return err
	}
	if !SameOrigin(server, request.URL) {
		return fmt.Errorf("%w: the request does not go to the origin of the server", ErrRefused)
	}
	return nil
}
