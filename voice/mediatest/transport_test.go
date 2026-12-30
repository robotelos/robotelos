// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// transportFault says how a memTransport differs from a right one. The zero value is a right transport.
type transportFault struct {
	deaf        bool // the handler gets nothing
	mute        bool // Play accepts and nothing is sent
	handsTwice  bool // the handler gets every frame twice
	hearsItself bool // the handler gets the own audio too, in the mix
	dropsIn     bool // every fourth frame does not reach the handler
	dropsOut    bool // every third frame from Play is not sent
	wrongRate   bool // Play uses the first 160 of 480 samples, so the tone is at a third of its pitch
	goesOn      bool // the last frame is sent again and again after the tone stopped
}

// memTransport is an AudioTransport on a socket of memNet, for virtual time. The transport of the product needs a real
// socket. Like that one it sends one frame for each 20 ms from a queue.
type memTransport struct {
	conn  socket
	peer  netip.AddrPort
	fault transportFault

	mu      sync.Mutex
	handler func([]int16)
	queue   [][]byte
	last    []byte // the newest frame that Play got
	idle    int    // ticks since the queue ran empty
	taken   int    // frames that left the queue
}

// joinMem returns a join for a mixer whose assistant is a memTransport.
func joinMem(m *mixer, fault transportFault) func(context.Context, socket, netip.AddrPort) (AudioTransport, error) {
	return func(ctx context.Context, conn socket, peer netip.AddrPort) (AudioTransport, error) {
		x := &memTransport{conn: conn, peer: peer, fault: fault}
		m.running.Go(x.receive)
		m.running.Go(func() { x.send(ctx) })
		return x, nil
	}
}

func (x *memTransport) SetAudioHandler(handler func([]int16)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.handler = handler
}

func (x *memTransport) Play(pcm []int16) error {
	if len(pcm) != 3*samples {
		return fmt.Errorf("a frame of %d samples", len(pcm))
	}
	frame := make([]byte, samples)
	for i := range frame {
		j := 3 * i
		if x.fault.wrongRate {
			frame[i] = nearestPCMU(pcm[i])
			continue
		}
		frame[i] = nearestPCMU(int16((int(pcm[j]) + int(pcm[j+1]) + int(pcm[j+2])) / 3))
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.queue, x.last = append(x.queue, frame), frame
	return nil
}

func (x *memTransport) send(ctx context.Context) {
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		x.mu.Lock()
		var frame []byte
		x.idle++
		if len(x.queue) > 0 {
			frame, x.queue, x.idle = x.queue[0], x.queue[1:], 0
			x.taken++
			if x.fault.mute || x.fault.dropsOut && x.taken%3 == 0 {
				frame = nil
			}
		} else if x.fault.goesOn && x.idle > 2 { // not a tick that came just before Play
			frame = x.last
		}
		x.mu.Unlock()
		if frame != nil {
			packet := append(make([]byte, headerBytes), frame...)
			packet[0] = 0x80
			_, _ = x.conn.WriteToUDPAddrPort(packet, x.peer)
		}
	}
}

func (x *memTransport) receive() {
	var packet [1500]byte
	for got := 1; ; got++ {
		n, err := x.conn.Read(packet[:])
		if err != nil {
			return
		}
		x.mu.Lock()
		handler, own := x.handler, x.last
		x.mu.Unlock()
		if handler == nil || x.fault.deaf || x.fault.dropsIn && got%4 == 0 {
			continue
		}
		pcm := make([]int16, 0, 2*samples)
		for i, value := range packet[headerBytes:n] {
			sample := decodePCMU(value)
			if x.fault.hearsItself && own != nil {
				sample += decodePCMU(own[i])
			}
			pcm = append(pcm, int16(sample), int16(sample))
		}
		handler(pcm)
		if x.fault.handsTwice {
			handler(pcm)
		}
	}
}

// runTransport runs one case in virtual time on a right mixer, with a memTransport as the assistant.
func runTransport(t *testing.T, fault transportFault, latency time.Duration, c testCase) (err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var m *mixer
		if m, err = newMixer(t.Context(), new(memNet).listen, wrongness{delay: func(mixState) time.Duration { return latency }}, false); err != nil {
			return
		}
		defer m.close()
		m.join = joinMem(m, fault)
		err = runCase(t.Context(), m, c, t.Logf)
	})
	return err
}

func TestARightTransportPassesEveryCase(t *testing.T) {
	t.Parallel()
	for _, latency := range []time.Duration{0, 100 * time.Millisecond, 400 * time.Millisecond} {
		for _, c := range cases {
			t.Run(fmt.Sprintf("latency %v/%s", latency, c.name), func(t *testing.T) {
				t.Parallel()
				if err := runTransport(t, transportFault{}, latency, c); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

// TestAWrongTransportFailsTheStatedCases is the proof that the cases listen to an assistant on a transport: each wrong
// transport fails exactly the stated cases, or at least them where the row says so, and no failure is an error of the test
// itself.
func TestAWrongTransportFailsTheStatedCases(t *testing.T) {
	t.Parallel()
	for _, w := range []struct {
		name    string
		fault   transportFault
		fails   []string
		atLeast bool // other cases fail too, and not the same ones in every run
	}{
		{"the handler gets nothing", transportFault{deaf: true}, []string{hearsBoth, nothing, twice, removeMore}, false},
		{
			"Play accepts and sends nothing",
			transportFault{mute: true},
			[]string{hearsBoth, bothHear, during, nothing, after, twice, removeMore, stops, unbroken},
			false,
		},
		{"the handler gets every frame twice", transportFault{handsTwice: true}, []string{hearsBoth, twice}, false},
		{"the assistant hears its own audio", transportFault{hearsItself: true}, []string{hearsBoth, twice}, false},
		// 11 to 14 of 50 frames are missing then, and the bound is 10. Every fourth frame from Play is no row: it is a limit.
		{"every fourth frame to the handler is dropped", transportFault{dropsIn: true}, []string{hearsBoth, twice}, false},
		{
			// The tone is at 300 Hz then. Its third harmonic is at 900 Hz too, at level 192, just under presentLevel.
			"the sample rate is wrong",
			transportFault{wrongRate: true},
			[]string{hearsBoth, bothHear, during, nothing, after, twice, removeMore, stops, unbroken},
			false,
		},
		{"the last frame goes on after the tone stopped", transportFault{goesOn: true}, []string{stops}, false},
		{"every third frame from Play is lost", transportFault{dropsOut: true}, []string{bothHear, during, twice}, true},
	} {
		t.Run(w.name, func(t *testing.T) {
			t.Parallel()
			var failed []string
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					if err := runTransport(t, w.fault, 0, c); err != nil {
						failed = append(failed, c.name)
						wantFailure(t, err)
						t.Log(err)
					}
				})
			}
			if w.atLeast {
				for _, name := range w.fails {
					if !slices.Contains(failed, name) {
						t.Errorf("failed cases\n     got %q\nat least %q", failed, w.fails)
						break
					}
				}
				return
			}
			if !slices.Equal(failed, w.fails) {
				t.Errorf("failed cases\n got %q\nwant %q", failed, w.fails)
			}
		})
	}
}

// handTransport is an AudioTransport that a test moves by hand.
type handTransport struct {
	handler func([]int16)
	played  chan []int16
	err     error
}

func (x *handTransport) SetAudioHandler(handler func([]int16)) { x.handler = handler }

func (x *handTransport) Play(pcm []int16) error {
	if x.err != nil {
		return x.err
	}
	select {
	case x.played <- pcm:
	default: // the test looks at the first one only
	}
	return nil
}

// startByHand returns an endpoint on a handTransport, and the end that the cases read from.
func startByHand(t *testing.T) (*handTransport, packetConn) {
	t.Helper()
	x := &handTransport{played: make(chan []int16, 1)}
	e := StartTransport(t.Context(), x, ToneA)
	t.Cleanup(e.Stop)
	return x, e.streams[0]
}

func TestATransportGetsTheToneAt24kHz(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x, _ := startByHand(t)
		pcm := <-x.played
		if len(pcm) != 480 {
			t.Fatalf("Play got %d samples, want 480", len(pcm))
		}
		frame := make([]byte, samples)
		for i := range frame {
			if pcm[3*i] != pcm[3*i+1] || pcm[3*i] != pcm[3*i+2] {
				t.Fatalf("sample %d is not repeated three times: %v", i, pcm[3*i:3*i+3])
			}
			frame[i] = nearestPCMU(pcm[3*i])
		}
		if got := level(frame, ToneA); got < 3*presentLevel {
			t.Errorf("the tone is at level %.0f", got)
		}
	})
}

// numbered returns frames of 16 kHz audio. Every sample that is kept says in which frame it is, and the others differ.
func numbered(frames int) []int16 {
	pcm := make([]int16, 0, 2*samples*frames)
	for i := range frames {
		for range samples {
			pcm = append(pcm, int16(8*(i+1)), 32124)
		}
	}
	return pcm
}

func TestAudioOfATransportBecomesPackets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x, conn := startByHand(t)
		pcm := numbered(1)
		x.handler(pcm)
		clear(pcm) // the transport may use it again
		x.handler(numbered(3))
		for i, want := range []int{8, 8, 16, 24} {
			packet, err := nextPacket(conn)
			if err != nil {
				t.Fatal(err)
			}
			if seq := binary.BigEndian.Uint16(packet[2:]); int(seq) != i {
				t.Errorf("packet %d has sequence %d", i, seq)
			}
			if at := binary.BigEndian.Uint32(packet[4:]); int(at) != i*samples {
				t.Errorf("packet %d has timestamp %d", i, at)
			}
			if !bytes.Equal(packet[headerBytes:], bytes.Repeat([]byte{nearestPCMU(int16(want))}, samples)) {
				t.Errorf("packet %d does not hold only sample %d: %v", i, want, packet[headerBytes:])
			}
		}
		setDeadline(t, conn, time.Second)
		if _, err := nextPacket(conn); !isTimeout(err) {
			t.Errorf("one more read gave %v, want a timeout", err)
		}
	})
}

func TestAudioOfAnotherLengthIsAFixtureError(t *testing.T) {
	for _, length := range []int{0, 1, 2*samples - 1, 2*samples + 1, 3 * samples} {
		synctest.Test(t, func(t *testing.T) {
			x, conn := startByHand(t)
			x.handler(make([]int16, length))
			_, err := nextPacket(conn)
			wantFixtureError(t, err, fmt.Sprintf("%d samples", length))
		})
	}
}

func TestAFullQueueOfATransportIsAFixtureError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x, conn := startByHand(t)
		x.handler(numbered(transportQueue))
		if _, err := nextPacket(conn); err != nil {
			t.Fatalf("the queue does not hold %d packets: %v", transportQueue, err)
		}
		x.handler(numbered(2)) // room for one
		for range 2 {          // it stays, so that no later check misses it
			_, err := nextPacket(conn)
			wantFixtureError(t, err, "queue")
		}
	})
}

func TestAnErrorOfATransportWakesABlockedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x, conn := startByHand(t)
		time.AfterFunc(time.Second, func() { x.handler(make([]int16, 1)) })
		_, err := nextPacket(conn)
		wantFixtureError(t, err, "1 samples")
	})
}

func TestDeadlinesOfATransportAreThoseOfASocket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x, conn := startByHand(t)
		read := func(want time.Duration, timeout bool) {
			t.Helper()
			start := time.Now()
			_, err := nextPacket(conn)
			if isTimeout(err) != timeout || !timeout && err != nil {
				t.Fatalf("the read gave %v, want a timeout: %t", err, timeout)
			}
			if took := time.Since(start); took != want {
				t.Errorf("the read took %v, want %v", took, want)
			}
		}
		setDeadline(t, conn, time.Second)
		read(time.Second, true)
		x.handler(numbered(1))
		read(0, true) // an expired deadline wins over a queued packet
		setDeadline(t, conn, time.Second)
		read(0, false)

		setDeadline(t, conn, time.Hour)
		time.AfterFunc(time.Second, func() { _ = conn.SetReadDeadline(time.Now()) })
		read(time.Second, true) // a new deadline wakes a blocked read

		if err := conn.SetReadDeadline(time.Time{}); err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(time.Minute, func() { x.handler(numbered(1)) })
		read(time.Minute, false) // the zero time is no deadline
	})
}

func TestAnErrorOfPlayIsTheSendError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		refused := errors.New("refused by Play")
		c := testCase{name: "passes", run: func(r *room) error {
			r.assistant = StartTransport(r.ctx, &handTransport{err: refused}, assistantTone)
			return poll(r.ctx, hearsLimit, func() (bool, error) { return r.assistant.sendErr.Load() != nil, nil })
		}}
		err := runCase(t.Context(), rightMixer(t), c, t.Logf)
		wantFixtureError(t, err, "send a tone")
		if !errors.Is(err, refused) {
			t.Errorf("%v does not keep the error of Play", err)
		}
	})
}

func TestEveryCodeWordSurvivesTheCodec(t *testing.T) {
	for code := range 256 {
		sample := decodePCMU(byte(code))
		got := nearestPCMU(int16(sample))
		if got != byte(code) && sample != 0 { // there are two zeros
			t.Errorf("code word %#02x is sample %d and comes back as %#02x", code, sample, got)
		}
		if back := decodePCMU(got); back != sample {
			t.Errorf("sample %d comes back as %d", sample, back)
		}
	}
}

// TestTheCodecHasTheValuesOfG711 uses values of table 2 of G.711, times four: there the samples have 14 bits.
func TestTheCodecHasTheValuesOfG711(t *testing.T) {
	for sample, code := range map[int16]byte{
		0: 0xff, 8: 0xfe, 120: 0xf0, 132: 0xef, 396: 0xdf, 924: 0xcf, 1980: 0xbf, 4092: 0xaf, 8316: 0x9f, 16764: 0x8f, 32124: 0x80,
		-8: 0x7e, -132: 0x6f, -32124: 0x00, 32767: 0x80, -32768: 0x00,
	} {
		if got := nearestPCMU(sample); got != code {
			t.Errorf("sample %d is %#02x, want %#02x", sample, got, code)
		}
		if abs := max(int(sample), -int(sample)); abs <= 32124 && decodePCMU(code) != int(sample) {
			t.Errorf("code word %#02x is %d, want %d", code, decodePCMU(code), sample)
		}
	}
}
