// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"strconv"
	"strings"
)

// The fakes of the tests read SIP with this parser of their own, not with sipgo, so that a mistake of sipgo is not hidden by
// sipgo on both sides (ADR 0051).

// message is a SIP request (method and uri) or response (status), as the fake far end read it.
type message struct {
	line        string
	method, uri string
	status      int
	headers     []header
	body        string
	size        int // the bytes of the datagram
}

type header struct{ name, value string }

// compactNames are the short forms of the headers that are read here.
var compactNames = map[string]string{"v": "Via", "f": "From", "t": "To", "i": "Call-ID", "m": "Contact", "l": "Content-Length"}

func parseMessage(data []byte) (message, bool) {
	head, body, ok := strings.Cut(string(data), "\r\n\r\n")
	if !ok {
		return message{}, false
	}
	lines := strings.Split(head, "\r\n")
	m := message{line: lines[0], body: body, size: len(data)}
	fields := strings.SplitN(m.line, " ", 3)
	switch {
	case len(fields) < 2:
		return message{}, false
	case fields[0] == "SIP/2.0":
		status, err := strconv.Atoi(fields[1])
		if err != nil {
			return message{}, false
		}
		m.status = status
	case len(fields) == 3 && fields[2] == "SIP/2.0":
		m.method, m.uri = fields[0], fields[1]
	default:
		return message{}, false
	}
	for _, line := range lines[1:] {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return message{}, false
		}
		name = strings.TrimSpace(name)
		if long, short := compactNames[strings.ToLower(name)]; short {
			name = long
		}
		m.headers = append(m.headers, header{name, strings.TrimSpace(value)})
	}
	return m, true
}

func (m message) all(name string) []string {
	var out []string
	for _, h := range m.headers {
		if strings.EqualFold(h.name, name) {
			out = append(out, h.value)
		}
	}
	return out
}

func (m message) get(name string) string {
	if v := m.all(name); len(v) > 0 {
		return v[0]
	}
	return ""
}

// recordRoute returns the entries of all Record-Route headers, each as received, split as the phone splits them.
func (m message) recordRoute() []string { return routeEntries(m.all("Record-Route")) }

// contactURI returns the URI of the Contact as the phone reads it.
func (m message) contactURI() string { return contactURI(m.get("Contact")) }
