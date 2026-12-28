// SPDX-FileCopyrightText: 2026 x-phone
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: MIT
//
// Adapted from internal/rtcp/rtcp.go of github.com/x-phone/xphone-go v0.7.0. The notice of that project:
//
// MIT License
//
// Copyright (c) 2026 x-phone
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

// Package rtcp builds and parses RTCP packets (RFC 3550, RFC 4585, RFC 5104) and keeps the
// receiver and sender statistics of one RTP stream for its reports. voice/softphone sends and reads its
// reports with it; the Transport of voice/rtp does not use it. Nothing in it reads a clock: every time is passed in.
package rtcp

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Packet types (RFC 3550 section 12.1, RFC 4585 section 6.1).
const (
	TypeSR   = 200
	TypeRR   = 201
	TypeSDES = 202
	TypeBYE  = 203
	TypePSFB = 206
)

const (
	version     = 2
	headerLen   = 4
	reportLen   = 24
	senderLen   = 24 // SSRC and sender info of an SR
	maxCount    = 31
	sdesCNAME   = 1
	fmtPLI      = 1 // RFC 4585 section 6.3.1
	fmtFIR      = 4 // RFC 5104 section 4.3.1.1
	firEntryLen = 8
	// maxLost and minLost bound the signed 24-bit cumulative loss.
	maxLost = 1<<23 - 1
	minLost = -1 << 23
)

// Packet is one packet of a compound RTCP packet: SR, RR, SDES, BYE, PLI, FIR or Raw.
type Packet interface {
	isPacket()
}

// ReportBlock is one reception report (RFC 3550 section 6.4.1).
type ReportBlock struct {
	SSRC         uint32
	FractionLost uint8
	// CumulativeLost is signed: duplicates can make it negative. The wire holds 24 bits.
	CumulativeLost int32
	HighestSeq     uint32 // extended highest sequence number received
	Jitter         uint32 // interarrival jitter in RTP timestamp units
	LastSR         uint32 // middle 32 bits of the NTP time of the last SR received
	DelaySinceSR   uint32 // in units of 1/65536 seconds
}

// SR is a sender report.
type SR struct {
	SSRC        uint32
	NTPTime     uint64
	RTPTime     uint32
	PacketCount uint32
	OctetCount  uint32
	Reports     []ReportBlock
}

// RR is a receiver report.
type RR struct {
	SSRC    uint32
	Reports []ReportBlock
}

// Chunk is the CNAME of one source in an SDES packet. Other SDES items are skipped.
type Chunk struct {
	SSRC  uint32
	CNAME string
}

// SDES is a source description packet.
type SDES struct {
	Chunks []Chunk
}

// BYE says that sources leave. Reason is optional.
type BYE struct {
	Sources []uint32
	Reason  string
}

// PLI is a picture loss indication: payload-specific feedback, FMT 1.
type PLI struct {
	SenderSSRC uint32
	MediaSSRC  uint32
}

// FIRRequest asks one source for a full intra frame.
type FIRRequest struct {
	SSRC uint32
	Seq  uint8
}

// FIR is a full intra request: payload-specific feedback, FMT 4.
type FIR struct {
	SenderSSRC uint32
	Requests   []FIRRequest
}

// Raw is a packet of a type this package does not read: its type, its count or FMT field,
// and the body after the four-byte header with any padding removed.
type Raw struct {
	Type    uint8
	Count   uint8
	Payload []byte
}

func (SR) isPacket()   {}
func (RR) isPacket()   {}
func (SDES) isPacket() {}
func (BYE) isPacket()  {}
func (PLI) isPacket()  {}
func (FIR) isPacket()  {}
func (Raw) isPacket()  {}

// errTruncated is wrapped by every error about a body shorter than its fields.
var errTruncated = errors.New("truncated")

// Parse reads every packet of a compound RTCP packet. An unknown type becomes a Raw packet.
// It returns an error for empty input, a wrong version, a header or body cut short, and a
// length field that runs past the data.
func Parse(data []byte) ([]Packet, error) {
	if len(data) == 0 {
		return nil, errors.New("rtcp: empty packet")
	}
	var out []Packet
	for offset := 0; offset < len(data); {
		rest := data[offset:]
		if len(rest) < headerLen {
			return nil, fmt.Errorf("rtcp: header at byte %d: %w", offset, errTruncated)
		}
		if v := rest[0] >> 6; v != version {
			return nil, fmt.Errorf("rtcp: version %d at byte %d", v, offset)
		}
		size := (int(binary.BigEndian.Uint16(rest[2:4])) + 1) * 4
		if size > len(rest) {
			return nil, fmt.Errorf("rtcp: length %d at byte %d runs past the %d bytes left", size, offset, len(rest))
		}
		body := rest[headerLen:size]
		if rest[0]&0x20 != 0 {
			if len(body) == 0 {
				return nil, fmt.Errorf("rtcp: padding bit at byte %d without a body", offset)
			}
			pad := int(body[len(body)-1])
			if pad == 0 || pad > len(body) {
				return nil, fmt.Errorf("rtcp: padding of %d bytes at byte %d in a body of %d", pad, offset, len(body))
			}
			body = body[:len(body)-pad]
		}
		p, err := parseOne(rest[1], rest[0]&maxCount, body)
		if err != nil {
			return nil, fmt.Errorf("rtcp: packet type %d at byte %d: %w", rest[1], offset, err)
		}
		out = append(out, p)
		offset += size
	}
	return out, nil
}

func parseOne(typ, count uint8, body []byte) (Packet, error) {
	switch typ {
	case TypeSR:
		if len(body) < senderLen+int(count)*reportLen {
			return nil, fmt.Errorf("sender report with %d blocks in %d bytes: %w", count, len(body), errTruncated)
		}
		return SR{
			SSRC:        binary.BigEndian.Uint32(body[0:4]),
			NTPTime:     binary.BigEndian.Uint64(body[4:12]),
			RTPTime:     binary.BigEndian.Uint32(body[12:16]),
			PacketCount: binary.BigEndian.Uint32(body[16:20]),
			OctetCount:  binary.BigEndian.Uint32(body[20:24]),
			Reports:     parseReportBlocks(body[senderLen:], count),
		}, nil
	case TypeRR:
		if len(body) < 4+int(count)*reportLen {
			return nil, fmt.Errorf("receiver report with %d blocks in %d bytes: %w", count, len(body), errTruncated)
		}
		return RR{SSRC: binary.BigEndian.Uint32(body[0:4]), Reports: parseReportBlocks(body[4:], count)}, nil
	case TypeSDES:
		return parseSDES(body, count)
	case TypeBYE:
		return parseBYE(body, count)
	case TypePSFB:
		switch count {
		case fmtPLI:
			if len(body) < 8 {
				return nil, fmt.Errorf("PLI of %d bytes: %w", len(body), errTruncated)
			}
			return PLI{SenderSSRC: binary.BigEndian.Uint32(body[0:4]), MediaSSRC: binary.BigEndian.Uint32(body[4:8])}, nil
		case fmtFIR:
			return parseFIR(body)
		}
	}
	return Raw{Type: typ, Count: count, Payload: append([]byte(nil), body...)}, nil
}

func parseReportBlocks(data []byte, count uint8) []ReportBlock {
	if count == 0 {
		return nil
	}
	blocks := make([]ReportBlock, count)
	for i := range blocks {
		b := data[i*reportLen : (i+1)*reportLen]
		lost := int32(uint32(b[5])<<16|uint32(b[6])<<8|uint32(b[7])) << 8 >> 8 // sign-extend 24 bits
		blocks[i] = ReportBlock{
			SSRC:           binary.BigEndian.Uint32(b[0:4]),
			FractionLost:   b[4],
			CumulativeLost: lost,
			HighestSeq:     binary.BigEndian.Uint32(b[8:12]),
			Jitter:         binary.BigEndian.Uint32(b[12:16]),
			LastSR:         binary.BigEndian.Uint32(b[16:20]),
			DelaySinceSR:   binary.BigEndian.Uint32(b[20:24]),
		}
	}
	return blocks
}

func parseSDES(body []byte, count uint8) (Packet, error) {
	var p SDES
	at := 0
	for range count {
		if len(body)-at < 4 {
			return nil, fmt.Errorf("SDES chunk at byte %d: %w", at, errTruncated)
		}
		chunk := Chunk{SSRC: binary.BigEndian.Uint32(body[at:])}
		at += 4
		for {
			if at >= len(body) {
				return nil, fmt.Errorf("SDES chunk without an end item: %w", errTruncated)
			}
			item := body[at]
			if item == 0 {
				at = (at + 4) &^ 3 // the end item and the padding to the next 32-bit word
				break
			}
			if len(body)-at < 2 || len(body)-at-2 < int(body[at+1]) {
				return nil, fmt.Errorf("SDES item %d at byte %d: %w", item, at, errTruncated)
			}
			value := body[at+2 : at+2+int(body[at+1])]
			if item == sdesCNAME {
				chunk.CNAME = string(value)
			}
			at += 2 + len(value)
		}
		p.Chunks = append(p.Chunks, chunk)
	}
	return p, nil
}

func parseBYE(body []byte, count uint8) (Packet, error) {
	if len(body) < int(count)*4 {
		return nil, fmt.Errorf("BYE with %d sources in %d bytes: %w", count, len(body), errTruncated)
	}
	var p BYE
	for i := range int(count) {
		p.Sources = append(p.Sources, binary.BigEndian.Uint32(body[i*4:]))
	}
	if rest := body[int(count)*4:]; len(rest) > 0 {
		if len(rest)-1 < int(rest[0]) {
			return nil, fmt.Errorf("BYE reason of %d bytes in %d: %w", rest[0], len(rest)-1, errTruncated)
		}
		p.Reason = string(rest[1 : 1+int(rest[0])])
	}
	return p, nil
}

func parseFIR(body []byte) (Packet, error) {
	if len(body) < 8+firEntryLen || (len(body)-8)%firEntryLen != 0 {
		return nil, fmt.Errorf("FIR of %d bytes: %w", len(body), errTruncated)
	}
	p := FIR{SenderSSRC: binary.BigEndian.Uint32(body[0:4])}
	for at := 8; at < len(body); at += firEntryLen {
		p.Requests = append(p.Requests, FIRRequest{SSRC: binary.BigEndian.Uint32(body[at:]), Seq: body[at+4]})
	}
	return p, nil
}

// appendHeader appends the common header of a packet whose body has n bytes, a multiple of 4.
func appendHeader(buf []byte, count, typ uint8, n int) []byte {
	buf = append(buf, version<<6|count, typ)
	return binary.BigEndian.AppendUint16(buf, uint16((headerLen+n)/4-1))
}

func checkReports(reports []ReportBlock) error {
	if len(reports) > maxCount {
		return fmt.Errorf("rtcp: %d report blocks, at most %d fit", len(reports), maxCount)
	}
	for _, r := range reports {
		if r.CumulativeLost > maxLost || r.CumulativeLost < minLost {
			return fmt.Errorf("rtcp: cumulative loss %d does not fit in 24 bits", r.CumulativeLost)
		}
	}
	return nil
}

func appendReports(buf []byte, reports []ReportBlock) []byte {
	for _, r := range reports {
		buf = binary.BigEndian.AppendUint32(buf, r.SSRC)
		lost := uint32(r.CumulativeLost) & 0xFFFFFF
		buf = append(buf, r.FractionLost, byte(lost>>16), byte(lost>>8), byte(lost))
		buf = binary.BigEndian.AppendUint32(buf, r.HighestSeq)
		buf = binary.BigEndian.AppendUint32(buf, r.Jitter)
		buf = binary.BigEndian.AppendUint32(buf, r.LastSR)
		buf = binary.BigEndian.AppendUint32(buf, r.DelaySinceSR)
	}
	return buf
}

// BuildSR encodes a sender report.
func BuildSR(sr SR) ([]byte, error) {
	if err := checkReports(sr.Reports); err != nil {
		return nil, fmt.Errorf("build sender report: %w", err)
	}
	n := senderLen + len(sr.Reports)*reportLen
	buf := appendHeader(make([]byte, 0, headerLen+n), uint8(len(sr.Reports)), TypeSR, n)
	buf = binary.BigEndian.AppendUint32(buf, sr.SSRC)
	buf = binary.BigEndian.AppendUint64(buf, sr.NTPTime)
	buf = binary.BigEndian.AppendUint32(buf, sr.RTPTime)
	buf = binary.BigEndian.AppendUint32(buf, sr.PacketCount)
	buf = binary.BigEndian.AppendUint32(buf, sr.OctetCount)
	return appendReports(buf, sr.Reports), nil
}

// BuildRR encodes a receiver report.
func BuildRR(rr RR) ([]byte, error) {
	if err := checkReports(rr.Reports); err != nil {
		return nil, fmt.Errorf("build receiver report: %w", err)
	}
	n := 4 + len(rr.Reports)*reportLen
	buf := appendHeader(make([]byte, 0, headerLen+n), uint8(len(rr.Reports)), TypeRR, n)
	buf = binary.BigEndian.AppendUint32(buf, rr.SSRC)
	return appendReports(buf, rr.Reports), nil
}

// BuildSDES encodes an SDES packet with one chunk that holds the CNAME of ssrc.
func BuildSDES(ssrc uint32, cname string) ([]byte, error) {
	if cname == "" || len(cname) > 255 {
		return nil, fmt.Errorf("build SDES: CNAME of %d bytes, want 1 to 255", len(cname))
	}
	n := (4 + 2 + len(cname) + 4) &^ 3 // SSRC, item, at least one zero byte, padded
	buf := appendHeader(make([]byte, 0, headerLen+n), 1, TypeSDES, n)
	buf = binary.BigEndian.AppendUint32(buf, ssrc)
	buf = append(buf, sdesCNAME, byte(len(cname)))
	buf = append(buf, cname...)
	return append(buf, make([]byte, headerLen+n-len(buf))...), nil
}

// BuildBYE encodes a BYE packet.
func BuildBYE(bye BYE) ([]byte, error) {
	if len(bye.Sources) > maxCount {
		return nil, fmt.Errorf("build BYE: %d sources, at most %d fit", len(bye.Sources), maxCount)
	}
	if len(bye.Reason) > 255 {
		return nil, fmt.Errorf("build BYE: reason of %d bytes, at most 255 fit", len(bye.Reason))
	}
	n := len(bye.Sources) * 4
	if bye.Reason != "" {
		n += (1 + len(bye.Reason) + 3) &^ 3
	}
	buf := appendHeader(make([]byte, 0, headerLen+n), uint8(len(bye.Sources)), TypeBYE, n)
	for _, s := range bye.Sources {
		buf = binary.BigEndian.AppendUint32(buf, s)
	}
	if bye.Reason != "" {
		buf = append(buf, byte(len(bye.Reason)))
		buf = append(buf, bye.Reason...)
	}
	return append(buf, make([]byte, headerLen+n-len(buf))...), nil
}

// BuildPLI encodes a picture loss indication.
func BuildPLI(p PLI) []byte {
	buf := appendHeader(make([]byte, 0, headerLen+8), fmtPLI, TypePSFB, 8)
	buf = binary.BigEndian.AppendUint32(buf, p.SenderSSRC)
	return binary.BigEndian.AppendUint32(buf, p.MediaSSRC)
}

// BuildFIR encodes a full intra request. The media source field of a FIR is zero.
func BuildFIR(f FIR) ([]byte, error) {
	if len(f.Requests) == 0 {
		return nil, errors.New("build FIR: no request")
	}
	n := 8 + len(f.Requests)*firEntryLen
	if headerLen+n > 0x10000*4 {
		return nil, fmt.Errorf("build FIR: %d requests do not fit", len(f.Requests))
	}
	buf := appendHeader(make([]byte, 0, headerLen+n), fmtFIR, TypePSFB, n)
	buf = binary.BigEndian.AppendUint32(buf, f.SenderSSRC)
	buf = binary.BigEndian.AppendUint32(buf, 0)
	for _, r := range f.Requests {
		buf = binary.BigEndian.AppendUint32(buf, r.SSRC)
		buf = append(buf, r.Seq, 0, 0, 0)
	}
	return buf, nil
}
