// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package rtp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	packet "github.com/pion/rtp"
)

func listen(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func addr(c *net.UDPConn) netip.AddrPort {
	return c.LocalAddr().(*net.UDPAddr).AddrPort()
}

func TestPCMUCodewords(t *testing.T) {
	for _, tc := range []struct {
		wire byte
		pcm  int16
	}{
		{0xff, 0},
		{0xfe, 8},
		{0x7e, -8},
		{0xcc, 1116},
		{0x80, 32124},
		{0x00, -32124},
	} {
		if got := DecodePCMU(tc.wire); got != tc.pcm {
			t.Errorf("decode(%#x)=%d, want %d", tc.wire, got, tc.pcm)
		}
		if got := EncodePCMU(tc.pcm); got != tc.wire {
			t.Errorf("encode(%d)=%#x, want %#x", tc.pcm, got, tc.wire)
		}
	}
	if EncodePCMU(-32768) != 0x00 || EncodePCMU(32767) != 0x80 {
		t.Fatal("outlying magnitudes must clip")
	}
}

func TestPCMUProfileOverUDP(t *testing.T) {
	client, peer, other := listen(t), listen(t), listen(t)
	tr, err := New(client, addr(peer))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	audio := make(chan []int16, 8)
	tr.SetAudioHandler(func(samples []int16) { audio <- samples })
	if err := tr.Join(ctx); err != nil {
		t.Fatal(err)
	}
	send := func(c *net.UDPConn, seq uint16, timestamp, ssrc uint32, payloadType uint8) {
		t.Helper()
		header := packet.Header{Version: 2, SequenceNumber: seq, Timestamp: timestamp, SSRC: ssrc, PayloadType: payloadType}
		p := packet.Packet{
			Header:  header,
			Payload: slices.Repeat([]byte{0xcc}, mediaFrame),
		}
		buf, err := p.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.WriteToUDPAddrPort(buf, addr(client)); err != nil {
			t.Fatal(err)
		}
	}
	receive := func() []int16 {
		t.Helper()
		select {
		case pcm := <-audio:
			return pcm
		case <-time.After(2 * time.Second):
			t.Fatal("no decoded audio")
			return nil
		}
	}

	send(other, 11, 100, 1, packet.PayloadTypePCMU)
	send(peer, 11, 100, 1, 8)
	send(peer, 65535, 0xffffff60, 3, packet.PayloadTypePCMU)
	samples := slices.Repeat([]int16{1116}, audioFrame)
	if got := receive(); !slices.Equal(got, samples) {
		t.Fatalf("wrong first frame: length=%d", len(got))
	}
	send(peer, 0, 0, 5, packet.PayloadTypePCMU)
	send(peer, 65535, 0xffffff60, 3, packet.PayloadTypePCMU)
	send(peer, 1, mediaFrame, 3, packet.PayloadTypePCMU)
	if got := receive(); !slices.Equal(got, append(make([]int16, audioFrame), samples...)) {
		t.Fatalf("wrong wraparound/loss frame: length=%d", len(got))
	}

	pcm := slices.Repeat([]int16{1116}, playFrame)
	for range 2 {
		if err := tr.Play(pcm); err != nil {
			t.Fatal(err)
		}
	}
	read := func() packet.Packet {
		t.Helper()
		if err := peer.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var buf [2048]byte
		n, from, err := peer.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			t.Fatal(err)
		}
		if normalize(from) != normalize(addr(client)) {
			t.Fatalf("unexpected sender %s", from)
		}
		var p packet.Packet
		if err := p.Unmarshal(buf[:n]); err != nil {
			t.Fatal(err)
		}
		if p.Version != 2 || p.PayloadType != packet.PayloadTypePCMU || !slices.Equal(p.Payload, slices.Repeat([]byte{0xcc}, mediaFrame)) {
			t.Fatalf("wrong outbound format: %+v", p.Header)
		}
		return p
	}
	first, second := read(), read()
	if !first.Marker || second.Marker || second.SSRC != first.SSRC ||
		second.SequenceNumber != first.SequenceNumber+1 ||
		second.Timestamp-first.Timestamp < mediaFrame ||
		(second.Timestamp-first.Timestamp)%mediaFrame != 0 {
		t.Fatalf("unexpected RTP progression: %+v then %+v", first.Header, second.Header)
	}
	cancel()
	select {
	case <-tr.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("transport remained open after cancellation")
	}
	if err := tr.Play(pcm); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("play after close: %v", err)
	}
}

func TestInterruptClearsBoundedQueue(t *testing.T) {
	tr, err := New(listen(t), addr(listen(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	pcm := make([]int16, playFrame)
	if err := tr.Play(pcm); err == nil {
		t.Fatal("accepted audio before join")
	}
	// Isolate queue behavior from the wall-clock packet writer.
	tr.joined = true
	for range queueFrames {
		if err := tr.Play(pcm); err != nil {
			t.Fatal(err)
		}
	}
	if err := tr.Play(pcm); err == nil {
		t.Fatal("accepted audio beyond the fixed queue capacity")
	}
	tr.Interrupt()
	if tr.count != 0 {
		t.Fatal("interrupt left queued audio")
	}
	if err := tr.Play(pcm); err != nil {
		t.Fatal(err)
	}
}
