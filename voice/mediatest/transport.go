// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"sync"
	"time"
)

// AudioTransport is what an endpoint needs of a voice transport. Play takes 20 ms of 24 kHz mono audio. The handler gets
// 16 kHz mono audio, some whole frames of 20 ms in each call.
type AudioTransport interface {
	SetAudioHandler(handler func([]int16))
	Play(pcm []int16) error
}

// transportQueue is how many packets wait for a reader: about 5 s of audio, so only a reader that is gone loses some.
const transportQueue = 256

// StartTransport is Start for an assistant on a voice transport. The transport must be joined already, and with a context
// that lasts as long as the call. StartTransport sets its audio handler; what arrives between the joining and that is lost.
//
// The frames that Play accepted count as sent, so one that the transport drops later counts as lost. An error of Play is
// an error of the fixture, as an error of a socket is.
//
// Only PCM comes out of the transport. So the sequence numbers that the log shows for this endpoint are its own count, and
// nobody sees the sequence and the SSRC that the transport received.
func StartTransport(ctx context.Context, t AudioTransport, hz int) *Endpoint {
	c := newTransportConn(t)
	t.SetAudioHandler(c.receive)
	return Start(ctx, c, netip.AddrPort{}, hz, 0, c)
}

// transportConn lets an endpoint use a transport like a socket. It converts between PCMU packets and PCM.
type transportConn struct {
	transport AudioTransport
	queue     chan [headerBytes + samples]byte
	failed    chan struct{} // closed when err is set

	mu       sync.Mutex
	err      error // the first fault of what the handler got. Every read after it returns it.
	seq      uint32
	deadline time.Time
	changed  chan struct{} // closed when the deadline changes
}

func newTransportConn(t AudioTransport) *transportConn {
	return &transportConn{
		transport: t, queue: make(chan [headerBytes + samples]byte, transportQueue),
		failed: make(chan struct{}), changed: make(chan struct{}),
	}
}

// WriteToUDPAddrPort plays the audio of one packet. The transport knows where to send it.
func (c *transportConn) WriteToUDPAddrPort(packet []byte, _ netip.AddrPort) (int, error) {
	pcm := make([]int16, 0, 3*samples)
	for _, value := range packet[headerBytes:] {
		sample := int16(decodePCMU(value))
		pcm = append(pcm, sample, sample, sample)
	}
	if err := c.transport.Play(pcm); err != nil {
		return 0, fmt.Errorf("play a frame: %w", err)
	}
	return len(packet), nil
}

// receive is the audio handler. A transport that fills a gap with silence gives more than one frame in a call.
func (c *transportConn) receive(pcm []int16) {
	c.mu.Lock()
	defer c.mu.Unlock()
	const frame = 2 * samples
	if len(pcm) == 0 || len(pcm)%frame != 0 {
		c.fail(fmt.Errorf("the transport gave %d samples, want a multiple of %d", len(pcm), frame))
		return
	}
	for ; len(pcm) > 0; pcm = pcm[frame:] {
		var packet [headerBytes + samples]byte
		packet[0] = 0x80
		binary.BigEndian.PutUint16(packet[2:], uint16(c.seq))
		binary.BigEndian.PutUint32(packet[4:], c.seq*samples)
		c.seq++
		for i := range samples {
			packet[headerBytes+i] = nearestPCMU(pcm[2*i])
		}
		select {
		case c.queue <- packet:
		default:
			c.fail(errors.New("the queue of received audio is full: nobody reads it"))
			return
		}
	}
}

// fail keeps the first error and wakes a blocked read. The caller holds the lock.
func (c *transportConn) fail(err error) {
	if c.err == nil {
		c.err = err
		close(c.failed)
	}
}

// Read behaves like the one of a *net.UDPConn. Lost audio is an error here and never a silence.
func (c *transportConn) Read(packet []byte) (int, error) {
	for {
		c.mu.Lock()
		err, deadline, changed := c.err, c.deadline, c.changed
		c.mu.Unlock()
		if err != nil {
			return 0, err
		}
		var expired <-chan time.Time
		if !deadline.IsZero() {
			left := time.Until(deadline)
			if left <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
			expired = time.After(left)
		}
		select {
		case <-c.failed:
		case <-changed:
		case <-expired:
		case next := <-c.queue:
			return copy(packet, next[:]), nil
		}
	}
}

// SetReadDeadline also counts for a Read that is already waiting. The zero time is no deadline.
func (c *transportConn) SetReadDeadline(at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = at
	close(c.changed)
	c.changed = make(chan struct{})
	return nil
}

// pcmuMagnitudes holds, for each magnitude of a 16-bit sample, the code word whose decoded value is the nearest. The table
// comes from decodePCMU, so no encoder of a backend or a transport has a part in what a case hears.
var pcmuMagnitudes = func() (table [1 << 15]byte) {
	step := 0 // of the 128 positive code words, which go down from 0xff as the sample goes up
	for magnitude := range table {
		for step < 127 && decodePCMU(byte(0xfe-step))-magnitude <= magnitude-decodePCMU(byte(0xff-step)) {
			step++
		}
		table[magnitude] = byte(0xff - step)
	}
	return table
}()

// nearestPCMU encodes a sample. A value that decodePCMU returns comes back as its code word, with one code for both zeros.
// Between two such values G.711 puts some borders a little lower than the middle that this function uses.
func nearestPCMU(sample int16) byte {
	if sample >= 0 {
		return pcmuMagnitudes[sample]
	}
	return pcmuMagnitudes[min(-int(sample), 1<<15-1)] &^ 0x80
}
