// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/emiago/sipgo/sip"
)

// maxUDPMessage is the largest SIP message that the transport of sipgo sends over UDP: 200 bytes below an MTU of 1500 (RFC
// 3261, 18.1.1). It refuses larger ones.
const maxUDPMessage = 1300

// sipParser reads SIP like the default parser of sipgo, but keeps Contact and Record-Route as received: the phone sends the
// routes of an answer back exactly as they came, and a parsed header is written again in sipgo's own way (ADR 0051).
var sipParser = sip.NewParser(sip.WithHeadersParsers(rawRoutes()))

func rawRoutes() sip.HeadersParser {
	parsers := maps.Clone(sip.DefaultHeadersParser())
	for _, name := range []string{"contact", "m", "record-route"} {
		delete(parsers, name)
	}
	return parsers
}

// proxyOnly is the SIP socket of a call as sipgo reads it. It hands on only datagrams from the IP of the proxy, and it swallows
// read errors other than a closed socket: the read loop of sipgo ends on any error, and Windows reports an unreachable port of
// an earlier datagram as one. Every STUN datagram goes to stun instead, also when no keep-alive runs: sipgo never sees, and so
// never logs, one.
type proxyOnly struct {
	*net.UDPConn
	proxy netip.Addr
	stun  func(b []byte, from netip.AddrPort) // must not wait or keep b
}

func (s proxyOnly) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, from, err := s.ReadFromUDPAddrPort(b)
		if errors.Is(err, net.ErrClosed) {
			return 0, nil, fmt.Errorf("softphone: read SIP: %w", err) // sipgo ends its read loop on net.ErrClosed
		}
		if err != nil || from.Addr().Unmap() != s.proxy {
			continue
		}
		if isStun(b[:n]) {
			if s.stun != nil {
				s.stun(b[:n], from)
			}
			continue
		}
		return n, net.UDPAddrFromAddrPort(unmapped(from)), nil
	}
}

func newBranch() string { return "z9hG4bK" + rand.Text() }

// headerValues returns the values of the headers with one of the names, as received, in order.
func headerValues(m *sip.Response, names ...string) []string {
	var out []string
	for _, h := range m.Headers() {
		if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, h.Name()) }) {
			out = append(out, h.Value())
		}
	}
	return out
}

// routeEntries returns the entries of Record-Route headers, each as received.
func routeEntries(values []string) []string {
	var out []string
	for _, v := range values {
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

// contactURI returns the URI of a Contact with all its parameters.
func contactURI(contact string) string {
	if _, rest, ok := strings.Cut(contact, "<"); ok {
		uri, _, _ := strings.Cut(rest, ">")
		return uri
	}
	uri, _, _ := strings.Cut(contact, ";") // without brackets the parameters belong to the header
	return strings.TrimSpace(uri)
}

// isFirstInvite reports whether m belongs to the INVITE of the call with Call-ID id.
func isFirstInvite(m sip.Message, id string) bool {
	callID, cseq := m.CallID(), m.CSeq()
	return callID != nil && string(*callID) == id && cseq != nil && cseq.MethodName == sip.INVITE && cseq.SeqNo == 1
}

// toTag returns the tag of the To header of m, empty when it has none.
func toTag(m sip.Message) string {
	if to := m.To(); to != nil {
		tag, _ := to.Params.Get("tag")
		return tag
	}
	return ""
}

// sdpPeer returns where the answer wants its audio, the codec it chose (PCMU or PCMA; the first of these in the format list of the
// answer, which is the order of its preference), and the payload type that the answer gives telephone-event (RFC 4733); events is -1
// when the answer has none.
func sdpPeer(sdp string) (peer netip.AddrPort, events int, chosen codec, err error) {
	var ip netip.Addr
	var port uint64
	var formats []string
	var sawCodec bool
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
			if port == 0 {
				p, c, ok := audioPort(fields)
				sawCodec = sawCodec || ok
				if ok && p != 0 {
					port, chosen, formats, inAudio = p, c, fields[3:], true
				}
			}
		case inAudio && events < 0 && len(fields) == 2 && strings.HasPrefix(fields[0], "a=rtpmap:"):
			format := strings.TrimPrefix(fields[0], "a=rtpmap:")
			n, err := strconv.ParseUint(format, 10, 7)
			encoding := strings.TrimSuffix(fields[1], "/1") // one channel may be named (RFC 8866, 6.6)
			if err == nil && n != 0 && n != 8 && slices.Contains(formats, format) && strings.EqualFold(encoding, "telephone-event/8000") {
				events = int(n)
			}
		}
	}
	if !sawCodec {
		return netip.AddrPort{}, -1, codec{}, errors.New("softphone: the SIP answer offers neither PCMU nor PCMA audio")
	}
	if port == 0 || !usable(ip) {
		return netip.AddrPort{}, -1, codec{}, errors.New("softphone: the SIP answer has no audio address")
	}
	return netip.AddrPortFrom(ip, uint16(port)), events, chosen, nil
}

// audioPort reads an m= line, given as its fields: the port of an audio line that names PCMU or PCMA, and the codec that comes first
// of them in its format list. found is false for any other line.
func audioPort(m []string) (port uint64, chosen codec, found bool) {
	if len(m) < 4 || m[0] != "m=audio" || m[2] != "RTP/AVP" {
		return 0, codec{}, false
	}
	for _, format := range m[3:] {
		if chosen, found = codecOfFormat(format); found {
			port, _ = strconv.ParseUint(m[1], 10, 16)
			return port, chosen, true
		}
	}
	return 0, codec{}, false
}

// usable reports whether the phone takes ip as the address of a stream of the far end.
func usable(ip netip.Addr) bool { return ip.IsGlobalUnicast() || ip.IsLoopback() }

// sdpOffer offers PCMU, PCMA and telephone-event (RFC 4733) for the keys 0-9, *, # and A-D, then the further sections.
func sdpOffer(media netip.AddrPort, sections ...MediaSection) string {
	var b strings.Builder
	fmt.Fprintf(&b, "v=0\r\no=- 1 1 IN IP4 %s\r\ns=Robotelos softphone\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 0 8 %d\r\n"+
		"a=rtpmap:0 PCMU/8000\r\na=rtpmap:8 PCMA/8000\r\na=rtpmap:%d telephone-event/8000\r\na=fmtp:%d 0-16\r\na=ptime:20\r\na=sendrecv\r\n",
		media.Addr(), media.Addr(), media.Port(), offeredEvents, offeredEvents, offeredEvents)
	for _, s := range sections {
		s.offerLines(&b)
	}
	return b.String()
}

// isAudioLine reports whether an m= line, given as its fields, is audio that names PCMU or PCMA, and has a port.
func isAudioLine(m []string) bool {
	port, _, found := audioPort(m)
	return found && port != 0
}
