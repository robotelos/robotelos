// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// heardFrame is what one received frame holds.
type heardFrame struct {
	levels map[int]float64 // by marker tone
	seq    uint16
	ssrc   uint32
	at     time.Time
}

func (f heardFrame) has(hz int) bool { return f.levels[hz] >= presentLevel }

// listener reads the streams of one endpoint without a pause and keeps what it heard, in order. It is the only reader
// of the sockets while it runs.
type listener struct {
	running sync.WaitGroup
	conns   []packetConn

	mu      sync.Mutex
	err     error
	streams [][]heardFrame // only appended to
}

func listen(e *Endpoint) *listener {
	l := &listener{conns: e.streams, streams: make([][]heardFrame, len(e.streams))}
	for i, conn := range l.conns {
		// Only stop ends the reading. An expired deadline would end it while packets are still queued.
		if err := conn.SetReadDeadline(time.Time{}); err != nil {
			l.fail(fmt.Errorf("set read deadline: %w", err))
		}
		l.running.Go(func() {
			for {
				packet, err := nextPacket(conn)
				if isTimeout(err) {
					return
				} else if err != nil {
					l.fail(err)
					return
				}
				f := heardFrame{
					levels: map[int]float64{},
					seq:    binary.BigEndian.Uint16(packet[2:]), ssrc: binary.BigEndian.Uint32(packet[8:]), at: time.Now(),
				}
				for _, hz := range []int{ToneA, ToneB, assistantTone} {
					f.levels[hz] = level(packet[headerBytes:], hz)
				}
				l.mu.Lock()
				l.streams[i] = append(l.streams[i], f)
				l.mu.Unlock()
			}
		})
	}
	return l
}

func (l *listener) fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = errors.Join(l.err, err)
}

// stop ends the readers, so that the endpoint can be read in another way.
func (l *listener) stop() {
	for _, conn := range l.conns {
		_ = conn.SetReadDeadline(time.Now()) // fails on a closed socket only, which ends the reader as well
	}
	l.running.Wait()
}

// heard returns the frames of each stream so far, without the first ones that skip counts.
func (l *listener) heard(skip []int) ([][]heardFrame, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	streams := slices.Clone(l.streams)
	for i, n := range skip {
		streams[i] = streams[i][min(n, len(streams[i])):]
	}
	return streams, l.err
}

// position returns the number of frames in each stream so far plus extra, as a value for skip.
func (l *listener) position(extra int) []int {
	l.mu.Lock()
	defer l.mu.Unlock()
	counts := make([]int, len(l.streams))
	for i, frames := range l.streams {
		counts[i] = len(frames) + extra
	}
	return counts
}

// longest returns the number of frames in the stream with the most.
func longest(streams [][]heardFrame) int {
	n := 0
	for _, frames := range streams {
		n = max(n, len(frames))
	}
	return n
}

// withTone keeps the frames that hold the tone.
func withTone(streams [][]heardFrame, hz int) [][]heardFrame {
	kept := make([][]heardFrame, len(streams))
	for i, frames := range streams {
		for _, f := range frames {
			if f.has(hz) {
				kept[i] = append(kept[i], f)
			}
		}
	}
	return kept
}

// holds reports whether some stream has the tone in toneFrames frames in a row.
func holds(streams [][]heardFrame, hz int) bool {
	for _, frames := range streams {
		row := 0
		for _, f := range frames {
			row++
			if !f.has(hz) {
				row = 0
			}
			if row == toneFrames {
				return true
			}
		}
	}
	return false
}

// gaps describes the holes in what was heard, for the log: packets that are missing between consecutive packets of one
// SSRC, changes of the SSRC, and the longest time between two frames with the tone.
func gaps(streams [][]heardFrame, hz int) string {
	lost, changes, pause := 0, 0, time.Duration(0)
	for _, frames := range streams {
		for i := 1; i < len(frames); i++ {
			if frames[i].ssrc != frames[i-1].ssrc {
				changes++
				continue
			}
			lost = max(lost, int(int16(frames[i].seq-frames[i-1].seq))-1) // modulo 2^16; a late packet is negative
		}
	}
	for _, frames := range withTone(streams, hz) {
		for i := 1; i < len(frames); i++ {
			pause = max(pause, frames[i].at.Sub(frames[i-1].at))
		}
	}
	return fmt.Sprintf("longest sequence gap %d packets, %d changes of SSRC, longest arrival gap %v", lost, changes, pause.Round(time.Millisecond))
}
