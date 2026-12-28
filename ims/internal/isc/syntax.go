// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"bytes"
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

// The checks in this file read the text that is sent on, not sipgo's view of it. They refuse what two readers could
// understand in two ways: the core must see in our message what we saw.

const (
	crlf       = "\r\n"
	whitespace = " \t"
	alphaNum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	tokenChars = alphaNum + "-.!%*_+`'~"
	hostChars  = alphaNum + ".-"
	userChars  = alphaNum + "-_.!~*'()&=+$%"
	// paramChars is paramchar of RFC 3261 without "%", so that no name or value can be written in a second way.
	paramChars = alphaNum + "-_.!~*'()[]/:&+$"
)

var errSyntax = errors.New("the message is not written as SIP asks for")

// onlyOf reports whether s has at least one byte and all are in chars.
func onlyOf(s, chars string) bool {
	for i := range len(s) {
		if strings.IndexByte(chars, s[i]) < 0 {
			return false
		}
	}
	return s != ""
}

// foldASCII reports whether a and b are equal without regard to the case of ASCII letters. strings.EqualFold also
// takes "ſ" for "s".
func foldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// checkHead checks the start line and the headers and returns the start line. Lines end with CR LF and nothing else,
// and TAB is the only other control character.
func checkHead(packet []byte) (startLine string, err error) {
	head, _, found := bytes.Cut(packet, []byte(crlf+crlf))
	if !found {
		return "", errSyntax
	}
	line, rest, more := bytes.Cut(head, []byte(crlf))
	startLine = string(line)
	if hasControl(line) || !isRequestLine(startLine) && !isStatusLine(startLine) {
		return "", errSyntax
	}
	for first := true; more; first = false {
		line, rest, more = bytes.Cut(rest, []byte(crlf))
		if hasControl(line) {
			return "", errSyntax
		}
		if len(line) > 0 && strings.IndexByte(whitespace, line[0]) >= 0 {
			if first {
				return "", errSyntax // nothing to continue
			}
			continue
		}
		name, _, colon := bytes.Cut(line, []byte(":"))
		if !colon || !onlyOf(strings.TrimRight(string(name), whitespace), tokenChars) {
			return "", errSyntax
		}
	}
	return startLine, nil
}

func hasControl(line []byte) bool {
	for _, c := range line {
		if c < ' ' && c != '\t' || c == 0x7f {
			return true
		}
	}
	return false
}

func isRequestLine(line string) bool {
	parts := strings.Split(line, " ")
	if len(parts) != 3 || !onlyOf(parts[0], tokenChars) || parts[1] == "" || parts[2] != "SIP/2.0" {
		return false
	}
	for _, c := range []byte(parts[1]) {
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}

const statusPrefix = "SIP/2.0 "

func isStatusLine(line string) bool {
	rest, ok := strings.CutPrefix(line, statusPrefix)
	return ok && len(rest) > 3 && onlyOf(rest[:3], "0123456789") && rest[3] == ' '
}

// routeURI is the part of a Route entry that says where a request goes.
type routeURI struct {
	host string
	port int // 0 if it is missing
}

// readRoute reads a Route entry that we can follow: <sip:user@host:port;parameters>, with lr, over UDP, and without
// maddr, which would name another destination. Everything else is refused, also what SIP allows, such as a display name.
// What follows the ">" is not looked at.
func readRoute(entry string) (uri routeURI, ok bool) {
	text, found := strings.CutPrefix(entry, "<")
	text, _, closed := strings.Cut(text, ">")
	if !found || !closed || len(text) < 4 || !foldASCII(text[:4], "sip:") {
		return uri, false
	}
	address, params, hasParams := strings.Cut(text[4:], ";")
	if user, rest, at := strings.Cut(address, "@"); at {
		if !onlyOf(user, userChars) {
			return uri, false
		}
		address = rest
	}
	if uri, ok = readHostPort(address); !ok {
		return uri, false
	}
	loose, transport := false, false
	for hasParams {
		var param string
		param, params, hasParams = strings.Cut(params, ";")
		name, value, hasValue := strings.Cut(param, "=")
		if !onlyOf(name, paramChars) || hasValue && !onlyOf(value, paramChars) {
			return uri, false
		}
		switch {
		case foldASCII(name, "lr"):
			loose = true
		case foldASCII(name, "maddr"):
			return uri, false
		case foldASCII(name, "transport"):
			if transport || !foldASCII(value, "udp") {
				return uri, false
			}
			transport = true
		}
	}
	return uri, loose
}

func readHostPort(address string) (uri routeURI, ok bool) {
	host, port, hasPort := strings.Cut(address, ":")
	if inner, bracketed := strings.CutPrefix(address, "["); bracketed {
		inner, rest, closed := strings.Cut(inner, "]")
		ip, err := netip.ParseAddr(inner)
		if err != nil || !closed || !ip.Is6() || ip.Zone() != "" {
			return uri, false
		}
		host = inner
		if port, hasPort = strings.CutPrefix(rest, ":"); !hasPort && rest != "" {
			return uri, false
		}
	} else if !onlyOf(host, hostChars) {
		return uri, false
	}
	uri.host = host
	if hasPort {
		number, err := strconv.Atoi(port)
		if len(port) > 5 || !onlyOf(port, "0123456789") || err != nil || number == 0 {
			return uri, false
		}
		uri.port = number
	}
	return uri, true
}

// isPlain reports whether the entry holds only its <URI> and parameters without quotes, so that the first comma after
// the ">" ends it for every reader.
func isPlain(entry string) bool {
	_, after, _ := strings.Cut(entry, ">")
	return !strings.ContainsAny(entry, "\"\\") && !strings.ContainsAny(after, "<>")
}

// toTag reads the tag of a To header. A "tag=" in quotes or inside the <URI> is none. It is not ok for text that ends
// inside quotes or brackets.
func toTag(value string) (tag string, tagged, ok bool) {
	var params []string
	start, bracketed, quoted := -1, false, false
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case quoted && c == '\\':
			i++
		case c == '"' && !bracketed:
			quoted = !quoted
		case quoted:
		case c == '<':
			bracketed = true
		case c == '>':
			bracketed = false
		case c == ';' && !bracketed:
			if start >= 0 {
				params = append(params, value[start:i])
			}
			start = i + 1
		}
	}
	if value == "" || quoted || bracketed {
		return "", false, false
	}
	if start >= 0 {
		params = append(params, value[start:])
	}
	for _, p := range params {
		if name, v, _ := strings.Cut(p, "="); foldASCII(strings.Trim(name, whitespace), "tag") {
			return strings.Trim(v, whitespace), true, true
		}
	}
	return "", false, true
}
