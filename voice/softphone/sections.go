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

// MediaSection is a further media section that a call offers after its audio, for a stream that the caller runs itself.
type MediaSection struct {
	Media      string   // the media of the m= line, for example "application"; not "audio"
	Port       uint16   // the port that the caller listens on; not 0
	Protocol   string   // the transport protocol, for example "UDP/DTLS/SCTP"
	Formats    []string // the formats of the m= line, at least one
	Attributes []string // the a= lines of the section, without "a="
}

// AnsweredSection is what the far end answered to one offered MediaSection.
type AnsweredSection struct {
	Media, Protocol string
	Formats         []string       // as answered; nil when the answer has no such section
	Address         netip.AddrPort // where the far end wants the stream; invalid when Rejected
	Rejected        bool           // the answer closed the section with port 0, or does not have it
	Attributes      []string       // the a= lines of the section, without "a="
	// SessionAttributes are the a= lines of the session, without "a=", for example fingerprint and setup. They count for the
	// section where it does not say otherwise itself.
	SessionAttributes []string
}

// DialOption changes one Dial.
type DialOption func(*dialOptions)

type dialOptions struct{ sections []MediaSection }

// WithMediaSections offers these media sections after the audio, with the address of the audio. Several of them add up.
func WithMediaSections(sections ...MediaSection) DialOption {
	sections = slices.Clone(sections)
	for i := range sections {
		sections[i].Formats = slices.Clone(sections[i].Formats)
		sections[i].Attributes = slices.Clone(sections[i].Attributes)
	}
	return func(o *dialOptions) { o.sections = append(o.sections, sections...) }
}

// MediaSections returns what the far end answered, one for each offered section and in their order. It is empty for a call
// without WithMediaSections. The caller may change what it gets.
func (c *Call) MediaSections() []AnsweredSection {
	out := slices.Clone(c.sections)
	for i := range out {
		out[i].Formats = slices.Clone(out[i].Formats)
		out[i].Attributes = slices.Clone(out[i].Attributes)
		out[i].SessionAttributes = slices.Clone(out[i].SessionAttributes)
	}
	return out
}

// checkSections refuses a section that could break out of its lines in the offer. Its errors quote no value: attributes can
// hold keys and passwords.
func checkSections(sections []MediaSection) error {
	for i, s := range sections {
		var field string
		switch {
		case !isToken(s.Media) || strings.EqualFold(s.Media, "audio"):
			field = "Media"
		case !isToken(strings.ReplaceAll(s.Protocol, "/", "")):
			field = "Protocol"
		case s.Port == 0:
			field = "Port"
		case len(s.Formats) == 0 || slices.ContainsFunc(s.Formats, func(f string) bool { return !isToken(f) }):
			field = "Formats"
		case slices.ContainsFunc(s.Attributes, func(a string) bool { return a == "" || strings.ContainsFunc(a, isControl) }):
			field = "Attributes"
		default:
			continue
		}
		return fmt.Errorf("softphone: media section %d: %s is not allowed", i, field)
	}
	return nil
}

// isToken reports whether s is a token of SDP (RFC 8866, 9): printable ASCII without space and separators.
func isToken(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r >= 0x7f || strings.ContainsRune(`"(),/:;<=>?@[\]`, r) })
}

// offerLines writes the section for the offer. It has no c= line: the one of the session counts.
func (s MediaSection) offerLines(b *strings.Builder) {
	fmt.Fprintf(b, "m=%s %d %s %s\r\n", s.Media, s.Port, s.Protocol, strings.Join(s.Formats, " "))
	for _, a := range s.Attributes {
		fmt.Fprintf(b, "a=%s\r\n", a)
	}
}

// sdpPart is the session of an SDP body, or one of its media sections.
type sdpPart struct {
	media       []string   // the fields of the m= line; nil for the session
	connections [][]string // the fields of the c= lines
	attributes  []string
}

func sdpParts(sdp string) (session sdpPart, media []sdpPart) {
	part := &session
	for line := range strings.Lines(sdp) {
		line = strings.TrimRight(line, "\r\n")
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case strings.HasPrefix(fields[0], "m="):
			media = append(media, sdpPart{media: fields})
			part = &media[len(media)-1]
		case strings.HasPrefix(fields[0], "c="):
			part.connections = append(part.connections, fields)
		case strings.HasPrefix(fields[0], "a="):
			_, attribute, _ := strings.Cut(line, "a=")
			part.attributes = append(part.attributes, attribute)
		}
	}
	return session, media
}

// answeredSections reads what the answer says to the offered sections: its media section i+1 answers offered[i], after the audio.
func answeredSections(sdp string, offered []MediaSection) ([]AnsweredSection, error) {
	session, media := sdpParts(sdp)
	if len(media) == 0 || !isAudioLine(media[0].media) {
		return nil, errors.New("softphone: the first media section of the SIP answer is not PCMU or PCMA audio")
	}
	if n := len(media) - 1; n > len(offered) {
		return nil, fmt.Errorf("softphone: the SIP answer has %d media sections after the audio, %d were offered", n, len(offered))
	}
	out := make([]AnsweredSection, len(offered))
	for i, o := range offered {
		out[i] = AnsweredSection{Media: o.Media, Protocol: o.Protocol, Rejected: true, SessionAttributes: slices.Clone(session.attributes)}
		if i+1 >= len(media) {
			continue
		}
		if err := out[i].read(media[i+1], session); err != nil {
			return nil, fmt.Errorf("softphone: media section %d of the SIP answer: %w", i+1, err)
		}
	}
	return out, nil
}

// read takes the media section of the answer to the offered section that s names.
func (s *AnsweredSection) read(part, session sdpPart) error {
	m := part.media
	if len(m) < 4 {
		return errors.New("the m= line is malformed")
	}
	if m[0] != "m="+s.Media || m[2] != s.Protocol {
		return errors.New("the media or the protocol differs from the offer")
	}
	port, err := strconv.ParseUint(m[1], 10, 16)
	if err != nil {
		return fmt.Errorf("read the port: %w", err)
	}
	s.Formats, s.Attributes = m[3:], part.attributes
	if port == 0 {
		return nil
	}
	connections := part.connections
	if len(connections) == 0 {
		connections = session.connections
	}
	ip, err := connectionAddress(connections)
	if err != nil {
		return err
	}
	s.Address, s.Rejected = netip.AddrPortFrom(ip, uint16(port)), false
	return nil
}

// connectionAddress returns the address of the last of the c= lines. Each of them must be usable.
func connectionAddress(connections [][]string) (ip netip.Addr, err error) {
	if len(connections) == 0 {
		return ip, errors.New("no c= line")
	}
	for _, c := range connections {
		if len(c) != 3 || c[0] != "c=IN" || c[1] != "IP4" {
			return netip.Addr{}, errors.New("a c= line is not IN IP4 with an address")
		}
		if ip, err = netip.ParseAddr(c[2]); err != nil {
			return netip.Addr{}, fmt.Errorf("read the address: %w", err)
		}
		if !ip.Is4() || !usable(ip) {
			return netip.Addr{}, errors.New("a c= line has no address to send to")
		}
	}
	return ip, nil
}
