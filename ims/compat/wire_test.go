// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compat

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const crlf = "\r\n"

// compactNames holds the one-letter names of the headers that the tests look up.
var compactNames = map[string]string{"v": "via", "f": "from", "t": "to", "i": "call-id", "l": "content-length", "c": "content-type"}

type header struct {
	name  string
	value string // as received, without the spaces around it
}

// message is a SIP message. The headers keep their order.
type message struct {
	start   string
	headers []header
	body    string
}

// bytes writes the message. It checks and adds nothing, so a test controls what is sent.
func (m message) bytes() []byte {
	var out strings.Builder
	out.WriteString(m.start + crlf)
	for _, h := range m.headers {
		out.WriteString(h.name + ": " + h.value + crlf)
	}
	out.WriteString(crlf + m.body)
	return []byte(out.String())
}

// parse reads one packet. It is strict: what it does not understand is an error.
func parse(packet []byte) (message, error) {
	head, body, found := bytes.Cut(packet, []byte(crlf+crlf))
	if !found {
		return message{}, errors.New("no empty line after the headers")
	}
	lines := strings.Split(string(head), crlf)
	m := message{start: lines[0], body: string(body)}
	if m.method() == "" && m.status() == 0 {
		return message{}, fmt.Errorf("start line %q", m.start)
	}
	for _, line := range lines {
		if strings.ContainsAny(line, "\r\n\x00") {
			return message{}, fmt.Errorf("control character in line %q", line)
		}
	}
	for _, line := range lines[1:] {
		name, value, colon := strings.Cut(line, ":")
		if !colon || name == "" || strings.ContainsAny(name, " \t") {
			return message{}, fmt.Errorf("header line %q", line)
		}
		m.headers = append(m.headers, header{name, strings.Trim(value, " \t")})
	}
	for _, name := range []string{"Call-ID", "Content-Length"} {
		if len(m.values(name)) != 1 {
			return message{}, fmt.Errorf("%d headers %s", len(m.values(name)), name)
		}
	}
	if length := m.values("Content-Length")[0]; length != strconv.Itoa(len(m.body)) {
		return message{}, fmt.Errorf("Content-Length %q for a body of %d bytes", length, len(m.body))
	}
	return m, nil
}

// method is empty for a response.
func (m message) method() string {
	parts := strings.Split(m.start, " ")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] != "SIP/2.0" {
		return ""
	}
	return parts[0]
}

// target is the Request-URI.
func (m message) target() string { return strings.Split(m.start, " ")[1] }

// status is 0 for a request.
func (m message) status() int {
	rest, found := strings.CutPrefix(m.start, "SIP/2.0 ")
	code, _, space := strings.Cut(rest, " ")
	status, err := strconv.Atoi(code)
	if !found || !space || err != nil || status < 100 || status > 699 {
		return 0
	}
	return status
}

func (h header) is(name string) bool {
	got := h.name
	if long, compact := compactNames[strings.ToLower(got)]; compact {
		got = long
	}
	return strings.EqualFold(got, name)
}

// values returns the value of each header line with this name.
func (m message) values(name string) []string {
	var values []string
	for _, h := range m.headers {
		if h.is(name) {
			values = append(values, h.value)
		}
	}
	return values
}

// list returns the entries of a header that may stand on several lines and hold several entries on one line.
func (m message) list(name string) []string {
	var entries []string
	for _, value := range m.values(name) {
		start, quoted, bracketed := 0, false, false
		for i, c := range value {
			switch {
			case c == '"':
				quoted = !quoted
			case quoted:
			case c == '<' || c == '>':
				bracketed = c == '<'
			case c == ',' && !bracketed:
				entries = append(entries, strings.Trim(value[start:i], " \t"))
				start = i + 1
			}
		}
		entries = append(entries, strings.Trim(value[start:], " \t"))
	}
	return entries
}

func TestParseKeepsOrderAndText(t *testing.T) {
	packet := "INVITE sip:+15550123@example.com SIP/2.0\r\n" +
		"v: SIP/2.0/UDP a.example.com;x=\"1,2\", SIP/2.0/UDP b.example.com\r\n" +
		"Route: <sip:c.example.com;a=1,2>\r\n" +
		"VIA:SIP/2.0/UDP d.example.com\r\n" +
		"i: call-1\r\nX-Odd:  two  spaces \r\nl: 4\r\n\r\n\r\n\r\n"
	m, err := parse([]byte(packet))
	if err != nil {
		t.Fatal(err)
	}
	if m.method() != "INVITE" || m.target() != "sip:+15550123@example.com" || m.status() != 0 || m.body != "\r\n\r\n" {
		t.Errorf("message = %+v", m)
	}
	wantVia := []string{`SIP/2.0/UDP a.example.com;x="1,2"`, "SIP/2.0/UDP b.example.com", "SIP/2.0/UDP d.example.com"}
	if got := m.list("Via"); !slices.Equal(got, wantVia) {
		t.Errorf("Via = %q", got)
	}
	if got := m.list("route"); !slices.Equal(got, []string{"<sip:c.example.com;a=1,2>"}) {
		t.Errorf("Route = %q", got)
	}
	if got := m.headers[4]; got != (header{"X-Odd", "two  spaces"}) {
		t.Errorf("header = %+v", got)
	}
	again, err := parse(m.bytes())
	if err != nil || again.start != m.start || !slices.Equal(again.headers, m.headers) || again.body != m.body {
		t.Errorf("written and read again: %+v, %v", again, err)
	}
}

func TestParseRefusesWhatItDoesNotUnderstand(t *testing.T) {
	const good = "SIP/2.0 200 OK\r\nCall-ID: call-1\r\nContent-Length: 0\r\n\r\n"
	if m, err := parse([]byte(good)); err != nil || m.status() != 200 || m.method() != "" {
		t.Fatalf("good message: %+v, %v", m, err)
	}
	for name, change := range map[string][2]string{
		"no end of headers":   {"\r\n\r\n", "\r\n"},
		"bare line feed":      {"call-1\r\n", "call-1\n"},
		"unknown version":     {"SIP/2.0", "SIP/3.0"},
		"status of two digit": {"200", "20"},
		"no colon":            {"Call-ID:", "Call-ID"},
		"folded line":         {"call-1", "call-1\r\n more"},
		"space before colon":  {"Call-ID:", "Call-ID :"},
		"no Call-ID":          {"Call-ID", "Other"},
		"two Call-IDs":        {"Call-ID: call-1", "Call-ID: call-1\r\ni: call-1"},
		"no length":           {"Content-Length", "Other"},
		"wrong length":        {"Length: 0", "Length: 1"},
	} {
		t.Run(name, func(t *testing.T) {
			if m, err := parse([]byte(strings.Replace(good, change[0], change[1], 1))); err == nil {
				t.Errorf("accepted as %+v", m)
			}
		})
	}
}
