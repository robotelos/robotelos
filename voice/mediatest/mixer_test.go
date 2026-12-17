// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// The legs of a call in the in-memory mixer.
const (
	legA = iota
	legB
	legX // the assistant
)

// stoppedFrames is how many frames without audio from the assistant count as its end in mixState. It is longer than the
// holes that a busy machine makes.
const stoppedFrames = 10

// mixState is what a wrong mixer can look at to decide when it is wrong.
type mixState struct {
	attaches, removes int
	frame             int // number of the output frame: the sample clock
	attachedFor       time.Duration
	removedFor        time.Duration
	againFor          time.Duration // since the second attach, 0 before it
	// stopped: the assistant is attached and has sent audio, and now sends none. stoppedFor is how long it sends none.
	stopped    bool
	stoppedFor time.Duration
}

func (s mixState) attached() bool { return s.attaches > 0 && s.removes == 0 }

// rightGain is the correct mixer: everybody hears the others, nobody hears themselves, and the assistant takes part
// from the first Attach to the first Remove.
func rightGain(s mixState, from, to int) float64 {
	if from == to || (from == legX || to == legX) && !s.attached() {
		return 0
	}
	return 1
}

// wrongness says how a mixer differs from the correct one. The zero value is the correct mixer.
type wrongness struct {
	gain              func(s mixState, from, to int) float64
	existsForever     bool
	existsNever       bool
	secondRemoveFails bool
	secondAttachNew   bool
	// copies is how many times each packet is sent to a leg, nil for once.
	copies func(s mixState, to int) int
	// delay is how much later a packet is sent, nil for at once. A mixer that only delays is not wrong.
	delay func(s mixState) time.Duration
}

// socket is a packetConn that its owner closes.
type socket interface {
	packetConn
	Close() error
}

// listenFunc opens a socket and returns its address.
type listenFunc func() (socket, netip.AddrPort, error)

func listenLoopback() (socket, netip.AddrPort, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, netip.AddrPort{}, fmt.Errorf("open a socket: %w", err)
	}
	return conn, conn.LocalAddr().(*net.UDPAddr).AddrPort(), nil
}

type leg struct {
	conn socket
	// to holds one address for a mix of all others, or one for each person for separate copies.
	to []netip.AddrPort
	// queue holds what came in and is not mixed yet. Every output frame takes one, so a stall loses none.
	queue  [][]byte
	spoken bool
	silent int // output frames since the queue ran empty
}

// mixer is a Call in memory. It mixes real RTP between the sockets that it is given, so the cases run as they do against
// a media server.
type mixer struct {
	open     listenFunc
	wrong    wrongness
	separate bool
	stop     context.CancelFunc
	running  sync.WaitGroup
	people   [2]*Endpoint
	// join puts an assistant on a voice transport, nil for a raw probe. It gets the socket of the assistant and the
	// address of the mixer.
	join func(ctx context.Context, conn socket, peer netip.AddrPort) (AudioTransport, error)

	mu        sync.Mutex
	conns     []socket
	legs      [3]*leg
	assistant *Endpoint
	id        string
	// The output frames of the first and the second Attach and of the first Remove.
	attachedAt, againAt, removedAt int
	state                          mixState
}

func newMixer(ctx context.Context, open listenFunc, wrong wrongness, separate bool) (*mixer, error) {
	if wrong.gain == nil {
		wrong.gain = rightGain
	}
	ctx, stop := context.WithCancel(ctx)
	m := &mixer{open: open, wrong: wrong, separate: separate, stop: stop}
	for i, tone := range []int{ToneA, ToneB} {
		person, err := m.addLeg(ctx, i, tone, 1)
		if err != nil {
			m.close()
			return nil, err
		}
		m.people[i] = person
	}
	m.running.Go(func() { m.mix(ctx) })
	return m, nil
}

func (m *mixer) close() {
	m.stop()
	m.mu.Lock()
	for _, conn := range m.conns {
		_ = conn.Close()
	}
	m.mu.Unlock()
	m.running.Wait()
}

func (m *mixer) listen() (socket, netip.AddrPort, error) {
	conn, address, err := m.open()
	if err != nil {
		return nil, netip.AddrPort{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conns = append(m.conns, conn)
	return conn, address, nil
}

// addLeg opens one leg and starts the endpoint on it. The endpoint receives that many streams.
func (m *mixer) addLeg(ctx context.Context, index, tone, streams int) (*Endpoint, error) {
	receive, peer, err := m.openLeg(index, streams)
	if err != nil {
		return nil, err
	}
	if index == legX && m.join != nil {
		transport, err := m.join(ctx, receive[0].(socket), peer)
		if err != nil {
			return nil, err
		}
		return StartTransport(ctx, transport, tone), nil
	}
	return Start(ctx, receive[0], peer, tone, uint32(index+1), receive...), nil
}

// openLeg opens the mixer's side and the endpoint's side of one leg. The endpoint sends to peer.
func (m *mixer) openLeg(index, streams int) (receive []packetConn, peer netip.AddrPort, err error) {
	conn, peer, err := m.listen()
	if err != nil {
		return nil, peer, err
	}
	l := &leg{conn: conn}
	receive = make([]packetConn, streams)
	for i := range receive {
		var address netip.AddrPort
		if receive[i], address, err = m.listen(); err != nil {
			return nil, peer, err
		}
		l.to = append(l.to, address)
	}
	m.mu.Lock()
	m.legs[index] = l
	m.mu.Unlock()
	m.running.Go(func() { m.read(l) })
	return receive, peer, nil
}

func (m *mixer) read(l *leg) {
	var packet [1500]byte
	for {
		n, err := l.conn.Read(packet[:])
		if err != nil {
			return
		}
		if n == headerBytes+samples {
			m.mu.Lock()
			l.queue, l.spoken = append(l.queue, slices.Clone(packet[headerBytes:n])), true
			m.mu.Unlock()
		}
	}
}

// mix sends one frame for each 20 ms that went by. A ticker drops ticks on a busy machine, so the clock counts and the
// mixer catches up.
func (m *mixer) mix(ctx context.Context) {
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	start, frame := time.Now(), 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			for ; frame < int(time.Since(start)/frameTime); frame++ {
				m.mixFrame(frame)
			}
		}
	}
}

func (m *mixer) mixFrame(frame int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var inputs [3][]byte // nil for a leg without audio
	for i, l := range m.legs {
		if l == nil {
			continue
		}
		l.silent++
		if len(l.queue) > 0 {
			inputs[i], l.queue, l.silent = l.queue[0], l.queue[1:], 0
		}
	}
	m.state.frame = frame
	s := m.state
	s.attachedFor = time.Duration(frame-m.attachedAt) * frameTime
	s.removedFor = time.Duration(frame-m.removedAt) * frameTime
	if s.attaches > 1 {
		s.againFor = time.Duration(frame-m.againAt) * frameTime
	}
	assistant := m.legs[legX]
	s.stopped = s.attached() && assistant != nil && assistant.spoken && assistant.silent > stoppedFrames
	if s.stopped {
		s.stoppedFor = time.Duration(assistant.silent) * frameTime
	}
	for to, out := range m.legs {
		if out == nil {
			continue
		}
		for stream, address := range out.to {
			var sum [samples]float64
			for from, in := range inputs {
				if in == nil || len(out.to) > 1 && from != stream && from != to {
					continue
				}
				if gain := m.wrong.gain(s, from, to); gain != 0 {
					for i, value := range in {
						sum[i] += gain * float64(decodePCMU(value))
					}
				}
			}
			var packet [headerBytes + samples]byte
			packet[0] = 0x80
			binary.BigEndian.PutUint16(packet[2:], uint16(frame))
			binary.BigEndian.PutUint32(packet[4:], uint32(frame)*samples)
			for i, value := range &sum {
				packet[headerBytes+i] = encodePCMU(int(value))
			}
			m.send(s, out.conn, to, packet[:], address)
		}
	}
}

// send sends one packet to an address of a leg, late or more than once when the mixer is made so.
func (m *mixer) send(s mixState, conn socket, to int, packet []byte, address netip.AddrPort) {
	copies, delay := 1, time.Duration(0)
	if m.wrong.copies != nil {
		copies = m.wrong.copies(s, to)
	}
	if m.wrong.delay != nil {
		delay = m.wrong.delay(s)
	}
	for range copies {
		if delay > 0 {
			time.AfterFunc(delay, func() { _, _ = conn.WriteToUDPAddrPort(packet, address) })
		} else {
			_, _ = conn.WriteToUDPAddrPort(packet, address)
		}
	}
}

// encodePCMU is the inverse of decodePCMU for the magnitudes that the marker tones reach.
func encodePCMU(sample int) byte {
	sign := byte(0)
	if sample < 0 {
		sign, sample = 0x80, -sample
	}
	sample = min(sample, 32635) + 132
	exponent := 0
	for sample>>(exponent+8) != 0 {
		exponent++
	}
	return ^(sign | byte(exponent<<4) | byte(sample>>(exponent+3))&15)
}

func (m *mixer) Humans() (a, b *Endpoint) { return m.people[0], m.people[1] }

func (m *mixer) Attach(ctx context.Context, id string, tone int) (*Endpoint, error) {
	m.mu.Lock()
	m.state.attaches++
	again := m.state.attaches > 1
	if !again {
		m.id, m.attachedAt = id, m.state.frame
	} else if m.state.attaches == 2 {
		m.againAt = m.state.frame
	}
	m.mu.Unlock()
	if again && !m.wrong.secondAttachNew {
		return m.assistant, nil
	}
	streams := 1
	if m.separate {
		streams = 2
	}
	assistant, err := m.addLeg(ctx, legX, tone, streams)
	if err != nil {
		return nil, err
	}
	m.assistant = assistant
	return assistant, nil
}

func (m *mixer) Remove(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id != m.id {
		return fmt.Errorf("remove of unknown resource %q", id)
	}
	m.state.removes++
	if m.state.removes == 1 {
		m.removedAt = m.state.frame
	}
	if m.wrong.secondRemoveFails && m.state.removes > 1 {
		return errors.New("no such resource")
	}
	return nil
}

func (m *mixer) Exists(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return id == m.id && (m.state.attached() || m.wrong.existsForever) && !m.wrong.existsNever, nil
}
