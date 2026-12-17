// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// message is a SIP request (method and uri) or response (status).
type message struct {
	line        string
	method, uri string
	status      int
	headers     []header
	body        string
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
	m := message{line: lines[0], body: body}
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

// recordRoute returns the entries of all Record-Route headers, each as received.
func (m message) recordRoute() []string {
	var out []string
	for _, v := range m.all("Record-Route") {
		start, inURI := 0, false
		for i, r := range v {
			switch {
			case r == '<':
				inURI = true
			case r == '>':
				inURI = false
			case r == ',' && !inURI:
				out = append(out, strings.TrimSpace(v[start:i]))
				start = i + 1
			}
		}
		out = append(out, strings.TrimSpace(v[start:]))
	}
	return out
}

// contactURI returns the URI of the Contact with all its parameters.
func (m message) contactURI() string {
	contact := m.get("Contact")
	if _, rest, ok := strings.Cut(contact, "<"); ok {
		uri, _, _ := strings.Cut(rest, ">")
		return uri
	}
	uri, _, _ := strings.Cut(contact, ";") // without brackets the parameters belong to the header
	return strings.TrimSpace(uri)
}

// sdpPeer returns where the answer wants its PCMU audio, and the payload type that the answer gives telephone-event (RFC 4733); events
// is -1 when the answer has none.
func sdpPeer(sdp string) (peer netip.AddrPort, events int, err error) {
	var ip netip.Addr
	var port uint64
	var formats []string
	inSession, inAudio := true, false
	events = -1
	for line := range strings.Lines(sdp) {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case len(fields) == 3 && fields[0] == "c=IN" && fields[1] == "IP4":
			if inSession || inAudio { // the c= of the session, or of the audio, which overrides it; not that of another stream
				ip, _ = netip.ParseAddr(fields[2])
			}
		case strings.HasPrefix(fields[0], "m="):
			inSession, inAudio = false, false
			if port == 0 && len(fields) >= 4 && fields[0] == "m=audio" && fields[2] == "RTP/AVP" && slices.Contains(fields[3:], "0") {
				port, _ = strconv.ParseUint(fields[1], 10, 16)
				formats, inAudio = fields[3:], true
			}
		case inAudio && events < 0 && len(fields) == 2 && strings.HasPrefix(fields[0], "a=rtpmap:"):
			format := strings.TrimPrefix(fields[0], "a=rtpmap:")
			n, err := strconv.ParseUint(format, 10, 7)
			encoding := strings.TrimSuffix(fields[1], "/1") // one channel may be named (RFC 8866, 6.6)
			if err == nil && n != 0 && slices.Contains(formats, format) && strings.EqualFold(encoding, "telephone-event/8000") {
				events = int(n)
			}
		}
	}
	if port == 0 || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) {
		return netip.AddrPort{}, -1, errors.New("softphone: the SIP answer has no PCMU audio address")
	}
	return netip.AddrPortFrom(ip, uint16(port)), events, nil
}

// sdpOffer offers PCMU and telephone-event (RFC 4733) for the keys 0-9, *, # and A-D.
func sdpOffer(media netip.AddrPort) string {
	return fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\ns=Robotelos softphone\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 0 %d\r\n"+
		"a=rtpmap:0 PCMU/8000\r\na=rtpmap:%d telephone-event/8000\r\na=fmtp:%d 0-16\r\na=ptime:20\r\na=sendrecv\r\n",
		media.Addr(), media.Addr(), media.Port(), offeredEvents, offeredEvents, offeredEvents)
}
