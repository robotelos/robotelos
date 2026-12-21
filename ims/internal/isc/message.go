// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"fmt"
	"strings"

	"github.com/emiago/sipgo/sip"
)

// parser reads only the header that says how long the body is. sipgo keeps every other header as the text it received.
// With its default parsers sipgo writes the parsed form: it drops repeated parameters, changes names and quotes, and
// damages a Via entry with a quoted parameter. We read the few headers we need from the text and write all others as
// they came.
var parser = sip.NewParser(sip.WithHeadersParsers(map[string]sip.HeaderParser{
	"content-length": sip.DefaultHeadersParser()["content-length"],
	"l":              sip.DefaultHeadersParser()["l"],
}))

var (
	parseViaEntry = sip.DefaultHeadersParser()["via"]
	viaName       = []byte("via")
)

type field struct{ name, value string }

// message is a SIP message whose start line, header values and body are the received text.
type message struct {
	startLine string
	// method is empty for a response. It is the received text: sipgo would turn "ack" into ACK.
	method string
	// target is the request URI. It is only set for a request.
	target sip.Uri
	fields []field
	body   []byte
}

// parseMessage reads a packet that passed checkHead. Both end the headers at the first empty line.
func parseMessage(packet []byte) (*message, error) {
	startLine, err := checkHead(packet)
	if err != nil {
		return nil, err
	}
	isResponse := strings.HasPrefix(startLine, statusPrefix)
	if isResponse {
		// sipgo takes a response whose reason starts with "SIP" for a request, so it gets another start line.
		packet = append([]byte(statusPrefix+"200 OK"), packet[len(startLine):]...)
	}
	parsed, err := parser.ParseSIP(packet)
	if err != nil {
		return nil, fmt.Errorf("parse SIP message: %w", err)
	}
	m := &message{startLine: startLine, body: parsed.Body()}
	var headers []sip.Header
	switch p := parsed.(type) {
	case *sip.Request:
		m.method, _, _ = strings.Cut(startLine, " ")
		m.target = p.Recipient
		headers = p.Headers()
	case *sip.Response:
		headers = p.Headers()
	}
	m.fields = make([]field, 0, len(headers)+2) // room for our Via and Max-Forwards
	for _, h := range headers {
		m.fields = append(m.fields, field{h.Name(), h.Value()})
	}
	if m.repeatsSingleHeader() {
		return nil, errSyntax
	}
	return m, nil
}

// singleHeaders may stand only once in a message. With two of them, two readers could take a different one.
var singleHeaders = []struct{ name, compact string }{
	{"Max-Forwards", ""}, {"Content-Length", "l"}, {"Call-ID", "i"}, {"CSeq", ""}, {"From", "f"}, {"To", "t"},
}

func (m *message) repeatsSingleHeader() bool {
	for _, single := range singleHeaders {
		count := 0
		for _, f := range m.fields {
			if f.is(single.name, single.compact) {
				count++
			}
		}
		if count > 1 {
			return true
		}
	}
	return false
}

func (m *message) bytes() []byte {
	size := len(m.startLine) + len(m.body) + 4
	for _, f := range m.fields {
		size += len(f.name) + len(f.value) + 4
	}
	out := make([]byte, 0, size)
	out = append(out, m.startLine...)
	out = append(out, "\r\n"...)
	for _, f := range m.fields {
		out = append(out, f.name...)
		out = append(out, ": "...)
		out = append(out, f.value...)
		out = append(out, "\r\n"...)
	}
	out = append(out, "\r\n"...)
	return append(out, m.body...)
}

// is reports whether the header has this name, in any letter case, or this compact name ("" for none).
func (f field) is(name, compact string) bool {
	return foldASCII(f.name, name) || compact != "" && foldASCII(f.name, compact)
}

// index returns the position of the first header with this name, or -1.
func (m *message) index(name, compact string) int {
	for i, f := range m.fields {
		if f.is(name, compact) {
			return i
		}
	}
	return -1
}

// firstTwo returns the first two entries of a header that may be repeated or hold a list, and how many of them there
// are. It is not ok if one of them is empty: some readers skip an empty entry, others do not.
func (m *message) firstTwo(name, compact string) (entries [2]string, count int, ok bool) {
	for _, f := range m.fields {
		if !f.is(name, compact) {
			continue
		}
		for rest, more := f.value, true; more; {
			var entry string
			entry, rest, more = firstEntry(rest)
			if entry == "" {
				return entries, count, false
			}
			entries[count] = entry
			count++
			if count == len(entries) {
				return entries, count, true
			}
		}
	}
	return entries, count, true
}

// removeFirst removes the first entry of a header that may be repeated or hold a list. The header must be there.
func (m *message) removeFirst(name, compact string) {
	i := m.index(name, compact)
	if _, rest, more := firstEntry(m.fields[i].value); more {
		m.fields[i].value = rest
		return
	}
	m.fields = append(m.fields[:i], m.fields[i+1:]...)
}

// firstEntry splits a header value at its first comma outside quotes and angle brackets.
func firstEntry(value string) (entry, rest string, more bool) {
	quoted, bracketed := false, false
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '<':
			bracketed = true
		case c == '>':
			bracketed = false
		case c == ',' && !bracketed:
			return strings.Trim(value[:i], whitespace), strings.Trim(value[i+1:], whitespace), true
		}
	}
	return strings.Trim(value, whitespace), "", false
}

// parseVia reads one Via entry. It is nil for text that is no Via entry, and for one with a comma in a quoted
// parameter, which sipgo takes for the end of the entry.
func parseVia(entry string) *sip.ViaHeader {
	header, err := parseViaEntry(viaName, entry)
	via, ok := header.(*sip.ViaHeader)
	if err != nil || !ok {
		return nil
	}
	return via
}

// param returns the value of a parameter, or "", without regard to the case of its name. sipgo leaves the spaces
// around "=" and ";", and the ";" after a quoted value, in the name.
func param(params sip.HeaderParams, name string) string {
	for _, p := range params {
		if foldASCII(strings.Trim(p.K, "; \t"), name) {
			return strings.Trim(p.V, whitespace)
		}
	}
	return ""
}
