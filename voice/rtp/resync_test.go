// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package rtp

import (
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	packet "github.com/pion/rtp"
)

const (
	realWire  byte  = 0xcc // decodes to 1116
	strayWire byte  = 0xfe // decodes to 8
	realPCM   int16 = 1116
)

// rig is a joined transport, its configured peer and a foreign socket.
type rig struct {
	t      *testing.T
	tr     *Transport
	client *net.UDPConn
	peer   *net.UDPConn
	other  *net.UDPConn
	audio  chan []int16
}

func newRig(t *testing.T) *rig {
	t.Helper()
	client, peer, other := listen(t), listen(t), listen(t)
	tr, err := New(client, addr(peer))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	r := &rig{t: t, tr: tr, client: client, peer: peer, other: other, audio: make(chan []int16, 256)}
	tr.SetAudioHandler(func(samples []int16) { r.audio <- samples })
	if err := tr.Join(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) send(from *net.UDPConn, seq uint16, timestamp, ssrc uint32, wire byte) {
	r.t.Helper()
	header := packet.Header{Version: 2, PayloadType: packet.PayloadTypePCMU, SequenceNumber: seq, Timestamp: timestamp, SSRC: ssrc}
	p := packet.Packet{
		Header:  header,
		Payload: slices.Repeat([]byte{wire}, mediaFrame),
	}
	buf, err := p.Marshal()
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := from.WriteToUDPAddrPort(buf, addr(r.client)); err != nil {
		r.t.Fatal(err)
	}
}

// collect reads frames until want frames ended in realPCM or two seconds pass.
// It returns the number of peer frames and of any other frames seen.
func (r *rig) collect(want int) (peerFrames, other int) {
	r.t.Helper()
	deadline := time.After(2 * time.Second)
	for peerFrames < want {
		select {
		case pcm := <-r.audio:
			if pcm[len(pcm)-1] == realPCM {
				peerFrames++
			} else {
				other++
			}
		case <-deadline:
			return peerFrames, other
		}
	}
	return peerFrames, other
}

func (r *rig) assertOpen() {
	r.t.Helper()
	select {
	case <-r.tr.Done():
		r.t.Fatal("transport closed")
	default:
	}
}

func TestResyncAfterStraySSRC(t *testing.T) {
	r := newRig(t)
	r.send(r.peer, 7, 700, 99, strayWire)
	for i := range 50 {
		r.send(r.peer, uint16(1000+i), uint32(5000+i*mediaFrame), 42, realWire)
	}
	if peerFrames, _ := r.collect(48); peerFrames < 48 {
		t.Fatalf("delivered %d real frames after a stray SSRC, want at least 48", peerFrames)
	}
	r.assertOpen()
}

func TestResyncAfterBackwardJump(t *testing.T) {
	r := newRig(t)
	r.send(r.peer, 40001, 900000, 42, realWire)
	for i := range 50 {
		r.send(r.peer, uint16(30000+i), uint32(100+i*mediaFrame), 42, realWire)
	}
	if peerFrames, _ := r.collect(48); peerFrames < 48 {
		t.Fatalf("delivered %d frames after a backward jump, want at least 48", peerFrames)
	}
	r.assertOpen()
}

func TestResyncAfterForwardJump(t *testing.T) {
	r := newRig(t)
	r.send(r.peer, 100, 100, 42, realWire)
	for i := range 50 {
		r.send(r.peer, uint16(20000+i), uint32(900000+i*mediaFrame), 42, realWire)
	}
	if peerFrames, _ := r.collect(48); peerFrames < 48 {
		t.Fatalf("delivered %d frames after a forward jump, want at least 48", peerFrames)
	}
}

func TestForeignAddressNeverResyncs(t *testing.T) {
	r := newRig(t)
	for i := range 5 {
		r.send(r.peer, uint16(10+i), uint32(i*mediaFrame), 42, realWire)
	}
	// A consecutive stream with a new SSRC would pass probation if it came from the peer.
	for i := range 10 {
		r.send(r.other, uint16(500+i), uint32(i*mediaFrame), 77, strayWire)
	}
	for i := range 5 {
		r.send(r.peer, uint16(15+i), uint32((5+i)*mediaFrame), 42, realWire)
	}
	peerFrames, other := r.collect(10)
	if peerFrames != 10 || other != 0 {
		t.Fatalf("got %d peer frames and %d foreign frames, want 10 and 0", peerFrames, other)
	}
}

func TestOversizedForeignDatagramIsSkipped(t *testing.T) {
	r := newRig(t)
	if _, err := r.other.WriteToUDPAddrPort(make([]byte, 4000), addr(r.client)); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		r.send(r.peer, uint16(10+i), uint32(i*mediaFrame), 42, realWire)
	}
	if peerFrames, _ := r.collect(5); peerFrames != 5 {
		t.Fatalf("delivered %d frames after an oversized datagram, want 5", peerFrames)
	}
	r.assertOpen()
	if err := r.tr.Play(make([]int16, playFrame)); err != nil {
		t.Fatalf("play after an oversized datagram: %v", err)
	}
	if err := r.peer.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var buf [2048]byte
	if _, _, err := r.peer.ReadFromUDPAddrPort(buf[:]); err != nil {
		t.Fatalf("no outbound packet after an oversized datagram: %v", err)
	}
}

func queued(tr *Transport) int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.count
}

// An IPv6 peer on an IPv4 socket makes every write fail without changing the API.
func unwritable(t *testing.T) *Transport {
	t.Helper()
	tr, err := New(listen(t), netip.MustParseAddrPort("[::1]:9"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	if err := tr.Join(t.Context()); err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestSendDropsFrameOnWriteError(t *testing.T) {
	tr := unwritable(t)
	pcm := make([]int16, playFrame)
	for range 3 {
		if err := tr.Play(pcm); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for queued(tr) > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := queued(tr); n != 0 {
		t.Fatalf("%d frames stayed queued after write errors", n)
	}
	select {
	case <-tr.Done():
		t.Fatal("transport closed after a few write errors")
	default:
	}
	if err := tr.Play(pcm); err != nil {
		t.Fatalf("play after write errors: %v", err)
	}
}

func TestSendStopsAfterConsecutiveWriteErrors(t *testing.T) {
	tr := unwritable(t)
	pcm := make([]int16, playFrame)
	deadline := time.After(5 * time.Second)
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-tr.Done():
			return
		case <-deadline:
			t.Fatal("transport stayed open after repeated write errors")
		case <-poll.C:
			if queued(tr) < queueFrames {
				_ = tr.Play(pcm)
			}
		}
	}
}
