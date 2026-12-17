// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build xphone_spike

package xphonespike

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"sort"

	"github.com/robotelos/robotelos/voice/rtp"
)

// Datagram is one captured IPv4 UDP datagram.
type Datagram struct {
	Source, Destination netip.AddrPort
	Payload             []byte
}

// ReadPcap reads the UDP datagrams of a classic pcap file. It knows Ethernet, raw IP and the two Linux cooked
// headers that "tcpdump -i any" writes. It does not reassemble fragments; RTP of 172 bytes is never fragmented.
func ReadPcap(path string) ([]Datagram, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read capture: %w", err)
	}
	if len(data) < 24 {
		return nil, errors.New("capture: no pcap header")
	}
	var order binary.ByteOrder
	switch binary.LittleEndian.Uint32(data) {
	case 0xa1b2c3d4, 0xa1b23c4d:
		order = binary.LittleEndian
	case 0xd4c3b2a1, 0x4d3cb2a1:
		order = binary.BigEndian
	default:
		return nil, errors.New("capture: not a classic pcap file")
	}
	link := order.Uint32(data[20:])
	var datagrams []Datagram
	for at := 24; at < len(data); {
		if at+16 > len(data) {
			return nil, io.ErrUnexpectedEOF
		}
		length := int(order.Uint32(data[at+8:]))
		at += 16
		if at+length > len(data) {
			return nil, io.ErrUnexpectedEOF
		}
		frame := data[at : at+length]
		at += length
		packet, ok := ipPayload(frame, link)
		if !ok {
			continue
		}
		if d, ok := udpDatagram(packet); ok {
			datagrams = append(datagrams, d)
		}
	}
	return datagrams, nil
}

func ipPayload(frame []byte, link uint32) ([]byte, bool) {
	var offset, typeAt int
	switch link {
	case 1: // Ethernet
		offset, typeAt = 14, 12
	case 113: // Linux cooked v1
		offset, typeAt = 16, 14
	case 276: // Linux cooked v2
		offset, typeAt = 20, 0
	case 101, 12: // raw IP
		return frame, true
	default:
		return nil, false
	}
	if len(frame) < offset || binary.BigEndian.Uint16(frame[typeAt:]) != 0x0800 {
		return nil, false
	}
	return frame[offset:], true
}

func udpDatagram(p []byte) (Datagram, bool) {
	if len(p) < 20 || p[0]>>4 != 4 || p[9] != 17 {
		return Datagram{}, false
	}
	header := int(p[0]&0x0f) * 4
	if binary.BigEndian.Uint16(p[6:])&0x1fff != 0 || len(p) < header+8 {
		return Datagram{}, false
	}
	src, _ := netip.AddrFromSlice(p[12:16])
	dst, _ := netip.AddrFromSlice(p[16:20])
	udp := p[header:]
	end := min(int(binary.BigEndian.Uint16(udp[4:])), len(udp))
	if end < 8 {
		return Datagram{}, false
	}
	return Datagram{
		Source:      netip.AddrPortFrom(src, binary.BigEndian.Uint16(udp[0:])),
		Destination: netip.AddrPortFrom(dst, binary.BigEndian.Uint16(udp[2:])),
		Payload:     udp[8:end],
	}, true
}

// Stream is one RTP stream, keyed by its addresses and SSRC.
type Stream struct {
	Source, Destination netip.AddrPort
	SSRC                uint32
	Packets             int
	Frames              [][]int16 // decoded PCMU frames in sequence order
	Events              []byte    // RFC 4733 telephone-events, one per end-marked event
}

// RTPStreams groups the datagrams into RTP streams. It decodes PCMU (payload type 0) with voice/rtp and keeps
// RFC 4733 events (payload type 101). Datagrams that are not RTP version 2 are skipped, so SIP never counts.
func RTPStreams(datagrams []Datagram) []*Stream {
	type key struct {
		src, dst netip.AddrPort
		ssrc     uint32
	}
	type frame struct {
		seq   uint16
		pcm   []int16
		index int
	}
	streams := map[key]*Stream{}
	frames := map[key][]frame{}
	lastEvent := map[key]uint32{}
	var order []key
	for i, d := range datagrams {
		p := d.Payload
		if len(p) < 12 || p[0]>>6 != 2 || p[0]&0x30 != 0 { // version 2, no padding, no extension
			continue
		}
		pt := p[1] & 0x7f
		if pt != 0 && pt != 101 {
			continue
		}
		headerLen := 12 + int(p[0]&0x0f)*4
		if len(p) < headerLen {
			continue
		}
		k := key{d.Source, d.Destination, binary.BigEndian.Uint32(p[8:])}
		s, ok := streams[k]
		if !ok {
			s = &Stream{Source: d.Source, Destination: d.Destination, SSRC: k.ssrc}
			streams[k] = s
			order = append(order, k)
		}
		s.Packets++
		body := p[headerLen:]
		switch pt {
		case 0:
			pcm := make([]int16, len(body))
			for j, b := range body {
				pcm[j] = rtp.DecodePCMU(b)
			}
			frames[k] = append(frames[k], frame{binary.BigEndian.Uint16(p[2:]), pcm, i})
		case 101:
			// An event ends with the E bit; senders repeat the end packet three times, with one timestamp.
			ts := binary.BigEndian.Uint32(p[4:])
			if len(body) >= 4 && body[1]&0x80 != 0 && lastEvent[k] != ts+1 {
				s.Events = append(s.Events, body[0])
				lastEvent[k] = ts + 1
			}
		}
	}
	out := make([]*Stream, 0, len(order))
	for _, k := range order {
		fs := frames[k]
		// Sequence numbers may wrap; capture order is a good start, so sort by distance from the first one.
		if len(fs) > 0 {
			first := fs[0].seq
			sort.SliceStable(fs, func(a, b int) bool { return fs[a].seq-first < fs[b].seq-first })
		}
		for _, f := range fs {
			streams[k].Frames = append(streams[k].Frames, f.pcm)
		}
		out = append(out, streams[k])
	}
	return out
}

// DTMFDigit maps an RFC 4733 event code to its digit.
func DTMFDigit(event byte) string {
	const digits = "0123456789*#ABCD"
	if int(event) < len(digits) {
		return digits[event : event+1]
	}
	return "?"
}
