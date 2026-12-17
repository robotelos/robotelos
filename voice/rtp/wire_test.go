// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package rtp_test

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/rtp"
)

// These tests read and write the bytes of RFC 3550 and G.711 by hand. The other
// tests of this package use Pion on both sides, so an error there could hide.
//
// No bound needs a fast reader. A late reader sees a packet later, and every bound
// says that something is not too early or not too many. What must happen at some
// time has the limit below.
//
// A stop of the machine at one exact place can make a right transport fail. There
// are two such places: more than 20 ms between the write deadline and the write
// (the frame is dropped, but its sequence number is used), and about 20 ms inside
// the ticker of Go (two packets get one timestamp). Both were forced by hand,
// neither was seen in a normal run. The second one could also break the rule on the
// marker; this is only read from the code.
const (
	tick       = 20 * time.Millisecond
	tickClock  = 160 // RTP clock units of one tick at 8000 Hz
	queueLimit = 12  // frames that the transport takes before it sends
	giveUp     = 30 * time.Second

	// Code words of G.711 mu-law. Each test frame has one level in the middle and
	// the two loudest words at its ends, so a shifted payload is seen.
	first  byte = 0x80
	last   byte = 0x00
	levelA byte = 0xcc
	levelB byte = 0xfe
	levelC byte = 0x7e
)

// linear holds the G.711 values of the code words above.
var linear = map[byte]int16{first: 32124, last: -32124, levelA: 1116, levelB: 8, levelC: -8}

// payload is the PCMU audio of one 20 ms frame.
func payload(level byte) []byte {
	b := slices.Repeat([]byte{level}, 160)
	b[0], b[159] = first, last
	return b
}

// samples is the audio of payload with each sample repeated: three times for the
// 24 kHz that Play takes, two times for the 16 kHz that the handler gets.
func samples(level byte, repeat int) []int16 {
	var pcm []int16
	for _, word := range payload(level) {
		pcm = append(pcm, slices.Repeat([]int16{linear[word]}, repeat)...)
	}
	return pcm
}

func socket(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func address(c *net.UDPConn) netip.AddrPort {
	a := c.LocalAddr().(*net.UDPAddr).AddrPort()
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
}

// probe is the media peer of one transport. It knows only bytes and times.
type probe struct {
	t     *testing.T
	tr    *rtp.Transport
	local netip.AddrPort // address of the transport
	peer  *net.UDPConn
	heard chan []int16
	// start is read before Join, so every tick of the transport comes at least
	// 20 ms after it.
	start time.Time

	count  int           // packets read
	at     time.Duration // time of the last read since start
	least  time.Duration // smallest at - passed of all packets read
	ssrc   uint32
	seq    uint16
	stamp  uint32
	passed time.Duration // sum of all timestamp steps
}

func join(t *testing.T) *probe {
	t.Helper()
	conn, peer := socket(t), socket(t)
	p := &probe{t: t, local: address(conn), peer: peer, heard: make(chan []int16, 64)}
	tr, err := rtp.New(conn, address(peer))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	p.tr = tr
	tr.SetAudioHandler(func(pcm []int16) { p.heard <- pcm })
	p.start = time.Now()
	if err := tr.Join(t.Context()); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *probe) play(level byte) {
	p.t.Helper()
	if err := p.tr.Play(samples(level, 3)); err != nil {
		p.t.Fatalf("play: %v", err)
	}
}

// sent is what one outbound packet says about itself.
type sent struct {
	level  byte
	marker bool
	step   uint32 // timestamp step from the packet before, 0 for the first one
}

// read takes the next packet and checks each byte and its time. It returns false
// when no packet came before the time limit.
func (p *probe) read(limit time.Duration) (sent, bool) {
	p.t.Helper()
	if err := p.peer.SetReadDeadline(time.Now().Add(limit)); err != nil {
		p.t.Fatal(err)
	}
	var buf [2048]byte
	n, from, err := p.peer.ReadFromUDPAddrPort(buf[:])
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return sent{}, false
	}
	if err != nil {
		p.t.Fatal(err)
	}
	before := p.at
	p.at = time.Since(p.start)
	p.count++
	b := buf[:n]
	if got := netip.AddrPortFrom(from.Addr().Unmap(), from.Port()); got != p.local {
		p.t.Fatalf("packet %d came from %s, want %s", p.count, got, p.local)
	}
	// 12 bytes of header and 160 of audio. 0x80 is version 2 without padding,
	// extension and CSRC. The second byte is the marker bit and payload type 0.
	if n != 172 || b[0] != 0x80 || b[1]&0x7f != 0 {
		p.t.Fatalf("packet %d has %d bytes and starts with % x, want 172 bytes, 80 and 00 or 80", p.count, n, b[:min(n, 12)])
	}
	out := sent{level: b[12+80], marker: b[1] == 0x80}
	if !slices.Equal(b[12:], payload(out.level)) {
		p.t.Fatalf("packet %d has wrong audio: % x", p.count, b[12:])
	}
	if due := time.Duration(p.count) * tick; p.at < due {
		p.t.Fatalf("packet %d came %s after the start, before its time %s", p.count, p.at, due)
	}

	seq, stamp, ssrc := binary.BigEndian.Uint16(b[2:]), binary.BigEndian.Uint32(b[4:]), binary.BigEndian.Uint32(b[8:])
	if p.count == 1 {
		if !out.marker {
			p.t.Fatal("the first packet has no marker")
		}
	} else {
		out.step = stamp - p.stamp
		if ssrc != p.ssrc {
			p.t.Fatalf("packet %d has SSRC %#x, want %#x", p.count, ssrc, p.ssrc)
		}
		if want := p.seq + 1; seq != want {
			p.t.Fatalf("packet %d has sequence %d, want %d", p.count, seq, want)
		}
		if out.step == 0 || out.step%tickClock != 0 {
			p.t.Fatalf("packet %d has timestamp step %d, want a positive multiple of 160", p.count, out.step)
		}
		if out.marker && out.step == tickClock {
			p.t.Fatalf("packet %d has a marker but follows the packet before without a pause", p.count)
		}
		p.passed += time.Duration(out.step/tickClock) * tick
		// The first packet belongs to a tick at least 20 ms after the start.
		if p.passed+tick > p.at {
			p.t.Fatalf("at packet %d the timestamps passed %s, but it came only %s after the start", p.count, p.passed, p.at)
		}
		// Without a marker the sender handled two ticks one after the other. The
		// ticker of Go gives the second one the first time of its 20 ms pattern
		// after the first one was taken. This is at most 20 ms after the packet
		// before arrived. The first packet belongs to a tick at least 20 ms after
		// the start, so the timestamps did not pass more than the time of the
		// packet before. A sender that was stopped keeps this rule too, except for a
		// stop inside the ticker.
		if !out.marker && p.passed > before {
			p.t.Fatalf("packet %d follows a pause without a marker: the timestamps passed %s, the packet before came at %s", p.count, p.passed, before)
		}
	}
	if late := p.at - p.passed; p.count == 1 || late < p.least {
		p.least = late
	}
	p.ssrc, p.seq, p.stamp = ssrc, seq, stamp
	return out, true
}

func (p *probe) next() sent {
	p.t.Helper()
	out, ok := p.read(giveUp)
	if !ok {
		p.t.Fatalf("no packet after packet %d", p.count)
	}
	return out
}

// ticks is the largest number of ticks that the transport can have had until now.
func (p *probe) ticks() int {
	return int(time.Since(p.start) / tick)
}

func TestWireSpeechAndPause(t *testing.T) {
	p := join(t)
	levels := []byte{levelA, levelB, levelC}
	played := 0
	expect := func() sent {
		t.Helper()
		out := p.next()
		if want := levels[(p.count-1)%len(levels)]; out.level != want {
			t.Fatalf("packet %d has level %#x, want %#x", p.count, out.level, want)
		}
		return out
	}

	// Speech. The queue always has frames, so the steps are 160. A busy machine
	// loses ticks and then has longer steps, so the test goes on until it saw 50.
	for plain := 0; p.count < 100 || plain < 50; {
		if time.Since(p.start) > giveUp {
			t.Fatalf("only %d of %d packets follow after one tick", plain, p.count)
		}
		for played < p.count+queueLimit-2 {
			p.play(levels[played%len(levels)])
			played++
		}
		if expect().step == tickClock {
			plain++
		}
	}
	for p.count < played {
		expect()
	}

	// Pauses. Nothing is sent, then the next packet has a marker and its timestamp
	// contains the pause. This is compared with the first tick and not with the
	// packet before, so ticks that are missing after each pause add up. The smallest
	// at - passed is the nearest value to the time of the first tick: each one is
	// this time and the delay of its packet.
	//
	// A pause does not end at a tick. A right sender that the machine stopped may
	// still take a tick from before the first Play, or may not see the pause at
	// all. The test then makes another pause.
	pauses := 0
	for good, began := 0, time.Now(); good < 3; {
		if out, ok := p.read(5*tick + tick/2); ok {
			t.Fatalf("packet %d was sent in a pause: %+v", p.count, out)
		}
		firstTick := p.least
		resumed := time.Since(p.start)
		for range 4 {
			p.play(levels[played%len(levels)])
			played++
		}
		out := expect()
		pauses++
		if out.marker && p.passed >= resumed-firstTick {
			good++
		} else if time.Since(began) > giveUp {
			t.Fatalf("after %d pauses only %d are good: %+v, the timestamps passed %s, want a marker and at least %s",
				pauses, good, out, p.passed, resumed-firstTick)
		}
		// The other frames show a burst: read finds timestamps before their time.
		for range 3 {
			expect()
		}
	}
	t.Logf("%d pauses for 3 good ones", pauses)
}

func TestWireInterrupt(t *testing.T) {
	p := join(t)
	for range queueLimit {
		p.play(levelA)
	}
	p.next()
	p.tr.Interrupt()
	// Interrupt takes the lock that the sender holds while it sends, so no packet is
	// on its way now.
	most := p.ticks()
	// The next frame shows where the old audio ends.
	p.play(levelB)
	for p.next().level != levelB {
		if p.count > most {
			t.Fatalf("packet %d still has old audio, at most %d were possible at the interrupt", p.count, most)
		}
	}
}

func TestWireClose(t *testing.T) {
	p := join(t)
	for range queueLimit {
		p.play(levelA)
	}
	p.next()
	if err := p.tr.Close(); err != nil {
		t.Fatal(err)
	}
	// Close does not wait for the sender, so one more packet can be on its way.
	most := p.ticks() + 1
	// Longer than the time of a full queue.
	for end := time.Now().Add(2 * queueLimit * tick); time.Now().Before(end); {
		if _, ok := p.read(time.Until(end)); ok && p.count > most {
			t.Fatalf("packet %d came after close, at most %d were possible", p.count, most)
		}
	}
}

// datagram writes an RTP packet. lead is the first byte (version, padding bit,
// extension bit and number of CSRC), kind the second (marker bit, payload type).
// middle stands between the SSRC and the audio.
func datagram(lead, kind byte, seq uint16, stamp uint32, middle, audio []byte, tail ...byte) []byte {
	b := []byte{
		lead, kind, byte(seq >> 8), byte(seq),
		byte(stamp >> 24), byte(stamp >> 16), byte(stamp >> 8), byte(stamp),
		0x0a, 0x0b, 0x0c, 0x0d,
	}
	return slices.Concat(b, middle, audio, tail)
}

// inbound is one packet to the transport and what its handler must get.
type inbound struct {
	name    string
	foreign bool // sent from a socket that is not the peer
	raw     []byte
	level   byte // 0: the handler gets nothing
	silence int  // lost frames that the handler gets as silence first
}

// hear sends the packets in order. A packet that must not be heard is found by the
// next one that must be, so the last one of a list is always heard.
func hear(t *testing.T, packets []inbound) {
	t.Helper()
	p, other := join(t), socket(t)
	for _, in := range packets {
		from := p.peer
		if in.foreign {
			from = other
		}
		if _, err := from.WriteToUDPAddrPort(in.raw, p.local); err != nil {
			t.Fatal(err)
		}
		if in.level == 0 {
			continue
		}
		want := append(make([]int16, in.silence*320), samples(in.level, 2)...)
		select {
		case got := <-p.heard:
			if !slices.Equal(got, want) {
				t.Fatalf("%s: the handler got %d samples with %d in the middle of the last frame, want %d with %d",
					in.name, len(got), got[len(got)-160], len(want), want[len(want)-160])
			}
		case <-time.After(giveUp):
			t.Fatalf("%s: the handler got nothing", in.name)
		}
	}
}

// The optional parts of RFC 3550 are valid from any sender. Today the transport
// takes them off and plays the 160 bytes of audio.
func TestWireReadsOptionalParts(t *testing.T) {
	csrc := []byte{0x11, 0x12, 0x13, 0x14, 0x21, 0x22, 0x23, 0x24}
	extension := []byte{0xab, 0xcd, 0x00, 0x01, 0x31, 0x32, 0x33, 0x34}
	oneByte := []byte{0xbe, 0xde, 0x00, 0x01, 0x10, 0x55, 0x00, 0x00} // RFC 8285
	hear(t, []inbound{
		{name: "plain", raw: datagram(0x80, 0x00, 100, 1000, nil, payload(levelA)), level: levelA},
		{name: "marker", raw: datagram(0x80, 0x80, 101, 1160, nil, payload(levelB)), level: levelB},
		{name: "two CSRC", raw: datagram(0x82, 0x00, 102, 1320, csrc, payload(levelA)), level: levelA},
		{name: "extension", raw: datagram(0x90, 0x00, 103, 1480, extension, payload(levelB)), level: levelB},
		{name: "one-byte extension", raw: datagram(0x90, 0x00, 104, 1640, oneByte, payload(levelA)), level: levelA},
		{name: "padding", raw: datagram(0xa0, 0x00, 105, 1800, nil, payload(levelB), 0, 0, 0, 4), level: levelB},
		{name: "all parts", raw: datagram(0xb2, 0x00, 106, 1960, slices.Concat(csrc, extension), payload(levelA), 0, 0, 0, 4), level: levelA},
		// 172 bytes as usual, but four of them are padding, so 156 are audio.
		{name: "short audio with padding", raw: datagram(0xa0, 0x00, 107, 2120, nil, payload(levelC)[:156], 0, 0, 0, 4)},
		{name: "plain after short audio", raw: datagram(0x80, 0x00, 107, 2120, nil, payload(levelB)), level: levelB},
	})
}

// A refused packet has the next sequence number. The right packet with this number
// is then heard without silence before it, so the refused one left no trace.
func TestWireRefusesPackets(t *testing.T) {
	hear(t, []inbound{
		{name: "first", raw: datagram(0x80, 0x00, 100, 1000, nil, payload(levelA)), level: levelA},
		{name: "foreign source", foreign: true, raw: datagram(0x80, 0x00, 101, 1160, nil, payload(levelC))},
		{name: "after foreign source", raw: datagram(0x80, 0x00, 101, 1160, nil, payload(levelB)), level: levelB},
		{name: "PCMA", raw: datagram(0x80, 0x08, 102, 1320, nil, payload(levelC))},
		{name: "after PCMA", raw: datagram(0x80, 0x00, 102, 1320, nil, payload(levelA)), level: levelA},
		{name: "161 bytes of audio", raw: datagram(0x80, 0x00, 103, 1480, nil, append(payload(levelC), levelC))},
		{name: "late", raw: datagram(0x80, 0x00, 101, 1160, nil, payload(levelC))},
		{name: "after late", raw: datagram(0x80, 0x00, 103, 1480, nil, payload(levelB)), level: levelB},
		{name: "repeated", raw: datagram(0x80, 0x00, 103, 1480, nil, payload(levelC))},
		{name: "after repeated", raw: datagram(0x80, 0x00, 104, 1640, nil, payload(levelA)), level: levelA},
	})
}

func TestWireWrap(t *testing.T) {
	t.Run("next packet", func(t *testing.T) {
		hear(t, []inbound{
			{name: "last number", raw: datagram(0x80, 0x00, 0xffff, 0xffffff60, nil, payload(levelA)), level: levelA},
			{name: "number zero", raw: datagram(0x80, 0x00, 0, 0, nil, payload(levelB)), level: levelB},
			{name: "late over the wrap", raw: datagram(0x80, 0x00, 0xffff, 0xffffff60, nil, payload(levelC))},
			{name: "number one", raw: datagram(0x80, 0x00, 1, 160, nil, payload(levelA)), level: levelA},
		})
	})
	t.Run("lost packet", func(t *testing.T) {
		hear(t, []inbound{
			{name: "before the lost one", raw: datagram(0x80, 0x00, 0xfffe, 0xfffffec0, nil, payload(levelA)), level: levelA},
			{name: "after the lost one", raw: datagram(0x80, 0x00, 0, 0, nil, payload(levelB)), level: levelB, silence: 1},
		})
	})
}
