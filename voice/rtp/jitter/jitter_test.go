// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package jitter

import (
	"slices"
	"sync"
	"testing"

	"github.com/pion/rtp"
)

func packet(seq uint16) *rtp.Packet {
	return &rtp.Packet{Version: 2, SequenceNumber: seq, SSRC: 0x1234}
}

func newBuffer(t *testing.T, cfg Config) *Buffer {
	t.Helper()
	b, err := New(cfg)
	if err != nil {
		t.Fatalf("New(%+v): %v", cfg, err)
	}
	return b
}

func push(b *Buffer, seqs ...uint16) {
	for _, s := range seqs {
		b.Push(packet(s))
	}
}

// popAll pops until Pop reports nothing and returns the sequence numbers in release order.
func popAll(b *Buffer) []uint16 {
	var out []uint16
	for {
		p, ok := b.Pop()
		if !ok {
			return out
		}
		out = append(out, p.SequenceNumber)
	}
}

func wantSeqs(t *testing.T, got []uint16, want ...uint16) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("popped %v, want %v", got, want)
	}
}

func TestInOrderStreamWaitsForDepth(t *testing.T) {
	b := newBuffer(t, Config{Depth: 3, Capacity: 10})
	push(b, 1, 2)
	if p, ok := b.Pop(); ok {
		t.Fatalf("Pop released %d before depth was reached", p.SequenceNumber)
	}
	push(b, 3)
	wantSeqs(t, popAll(b), 1, 2, 3)
	if s := b.Stats(); s.Pushed != 3 || s.Popped != 3 || s.LateOrDuplicate+s.Outliers+s.Overflowed != 0 {
		t.Fatalf("stats %+v", s)
	}
}

func TestReorderedPacketsPopInOrder(t *testing.T) {
	b := newBuffer(t, Config{Depth: 3, Capacity: 10})
	push(b, 1, 3, 2)
	wantSeqs(t, popAll(b), 1, 2, 3)
}

func TestNilPacketIsIgnored(t *testing.T) {
	b := newBuffer(t, Config{Depth: 1, Capacity: 1})
	b.Push(nil)
	if b.Len() != 0 || b.Stats().Pushed != 0 {
		t.Fatalf("nil push changed the buffer: len %d, stats %+v", b.Len(), b.Stats())
	}
}

func TestDuplicateIsDropped(t *testing.T) {
	b := newBuffer(t, Config{Depth: 2, Capacity: 10})
	push(b, 1, 1, 2, 2)
	wantSeqs(t, popAll(b), 1, 2)
	if got := b.Stats().LateOrDuplicate; got != 2 {
		t.Fatalf("LateOrDuplicate = %d, want 2", got)
	}
}

func TestLateAndDuplicateAfterPopAreDropped(t *testing.T) {
	b := newBuffer(t, Config{Depth: 1, Capacity: 10})
	push(b, 5)
	wantSeqs(t, popAll(b), 5)
	push(b, 4, 5)
	if p, ok := b.Pop(); ok {
		t.Fatalf("Pop released %d after 5 was popped", p.SequenceNumber)
	}
	if s := b.Stats(); s.LateOrDuplicate != 2 || s.Outliers != 0 {
		t.Fatalf("stats %+v, want two late or duplicate packets", s)
	}
}

func TestMisorderedStartPopsInOrderWithoutRestart(t *testing.T) {
	for _, order := range [][]uint16{{2, 1, 3}, {3, 1, 2}} {
		b := newBuffer(t, Config{Depth: 3, Capacity: 10, MaxMisorder: 2, MaxDropout: 100})
		push(b, order...)
		wantSeqs(t, popAll(b), 1, 2, 3)
		if s := b.Stats(); s.Restarts != 0 || s.Outliers != 0 || s.LateOrDuplicate != 0 {
			t.Fatalf("order %v: stats %+v", order, s)
		}

		// The same after Reset: the next push starts a new epoch.
		push(b, 40, 41, 42)
		b.Reset()
		push(b, order[0]+1000, order[1]+1000, order[2]+1000)
		wantSeqs(t, popAll(b), 1001, 1002, 1003)
		if s := b.Stats(); s.Restarts != 0 || s.Outliers != 0 {
			t.Fatalf("order %v after Reset: stats %+v", order, s)
		}
	}
}

func TestMisorderDirectlyAfterRestart(t *testing.T) {
	for _, order := range [][]uint16{{5003, 5002, 5004}, {5004, 5002, 5003}} {
		b := newBuffer(t, Config{Depth: 5, Capacity: 10, MaxMisorder: 2, MaxDropout: 100})
		push(b, 1, 2)
		// 5000 and 5001 are two consecutive outliers: the stream restarted with 5000.
		push(b, 5000, 5001)
		push(b, order...)
		wantSeqs(t, popAll(b), 5000, 5001, 5002, 5003, 5004)
		if s := b.Stats(); s.Restarts != 1 || s.Outliers != 2 || s.DiscardedOnRestart != 2 || s.LateOrDuplicate != 0 {
			t.Fatalf("order %v: stats %+v", order, s)
		}
	}
}

// outcome is how a single push was classified, read from the counters.
type outcome string

const (
	accepted outcome = "accepted"
	late     outcome = "late"
	outlier  outcome = "outlier"
)

func classify(t *testing.T, b *Buffer, seq uint16) outcome {
	t.Helper()
	before, held := b.Stats(), b.Len()
	b.Push(packet(seq))
	after := b.Stats()
	switch {
	case b.Len() == held+1:
		return accepted
	case after.LateOrDuplicate == before.LateOrDuplicate+1:
		return late
	case after.Outliers == before.Outliers+1:
		return outlier
	}
	t.Fatalf("push %d: no counter moved", seq)
	return ""
}

func TestBoundariesAfterAPop(t *testing.T) {
	const ref, maxDropout, maxMisorder = 10000, 1000, 50
	cases := []struct {
		name   string
		offset int
		want   outcome
	}{
		{"fwd 1", 1, accepted},
		{"fwd MaxDropout", maxDropout, accepted},
		{"fwd MaxDropout+1", maxDropout + 1, outlier},
		{"fwd 0x7FFF", 0x7FFF, outlier},
		{"fwd 0x8000 (half-range tie)", 0x8000, outlier},
		{"fwd 0x8001", 0x8001, outlier},
		{"fwd 0 (the popped packet again)", 0, late},
		{"back 1", -1, late},
		{"back MaxMisorder", -maxMisorder, late},
		{"back MaxMisorder+1", -(maxMisorder + 1), outlier},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := newBuffer(t, Config{Depth: 1, Capacity: 4, MaxDropout: maxDropout, MaxMisorder: maxMisorder})
			push(b, ref)
			wantSeqs(t, popAll(b), ref)
			if got := classify(t, b, uint16(ref+c.offset)); got != c.want {
				t.Fatalf("seq %d after popping %d: %s, want %s", uint16(ref+c.offset), ref, got, c.want)
			}
		})
	}
}

// Before the first pop the reference is first-(MaxMisorder+1). The forward boundary is then
// first+MaxDropout-MaxMisorder-1, and the backward one first-2*MaxMisorder-1.
func TestBoundariesBeforeTheFirstPop(t *testing.T) {
	const first, maxDropout, maxMisorder = 10000, 1000, 50
	cases := []struct {
		name string
		seq  int
		want outcome
	}{
		{"oldest that may precede the first", first - maxMisorder, accepted},
		{"virtual reference itself", first - maxMisorder - 1, late},
		{"last late", first - 2*maxMisorder - 1, late},
		{"first outlier behind", first - 2*maxMisorder - 2, outlier},
		{"last accepted ahead", first + maxDropout - maxMisorder - 1, accepted},
		{"first outlier ahead", first + maxDropout - maxMisorder, outlier},
		{"the first again", first, late},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := newBuffer(t, Config{Depth: 4, Capacity: 4, MaxDropout: maxDropout, MaxMisorder: maxMisorder})
			push(b, first)
			if got := classify(t, b, uint16(c.seq)); got != c.want {
				t.Fatalf("seq %d after first %d: %s, want %s", c.seq, first, got, c.want)
			}
		})
	}
}

func TestSingleStrayOutlierDoesNotRestart(t *testing.T) {
	b := newBuffer(t, Config{Depth: 1, Capacity: 10})
	push(b, 1)
	wantSeqs(t, popAll(b), 1)
	push(b, 20000, 2, 30000, 30002, 3)
	wantSeqs(t, popAll(b), 2, 3)
	if s := b.Stats(); s.Restarts != 0 || s.Outliers != 3 {
		t.Fatalf("stats %+v, want 3 outliers and no restart", s)
	}
}

func TestTwoConsecutiveOutliersRestart(t *testing.T) {
	b := newBuffer(t, Config{Depth: 2, Capacity: 10})
	push(b, 1, 2, 3)
	push(b, 40000, 40001)
	if s := b.Stats(); s.Restarts != 1 || s.DiscardedOnRestart != 3 || s.Outliers != 2 {
		t.Fatalf("stats %+v", s)
	}
	push(b, 4) // the old stream is an outlier of the new epoch
	wantSeqs(t, popAll(b), 40000, 40001)
}

func TestWraparound(t *testing.T) {
	b := newBuffer(t, Config{Depth: 4, Capacity: 10})
	push(b, 65534, 0, 65535, 1)
	wantSeqs(t, popAll(b), 65534, 65535, 0, 1)
	push(b, 65535)
	if b.Len() != 0 || b.Stats().LateOrDuplicate != 1 {
		t.Fatalf("65535 after 1 was not late: len %d, stats %+v", b.Len(), b.Stats())
	}
}

func TestPrimesAgainAfterRunningEmpty(t *testing.T) {
	b := newBuffer(t, Config{Depth: 2, Capacity: 10})
	push(b, 1, 2)
	wantSeqs(t, popAll(b), 1, 2)
	push(b, 3)
	if p, ok := b.Pop(); ok {
		t.Fatalf("Pop released %d before priming again", p.SequenceNumber)
	}
	push(b, 4)
	wantSeqs(t, popAll(b), 3, 4)
}

func TestDrainReleasesTheTail(t *testing.T) {
	b := newBuffer(t, Config{Depth: 3, Capacity: 10})
	push(b, 1, 2)
	b.Drain()
	wantSeqs(t, popAll(b), 1, 2)
	push(b, 3)
	if p, ok := b.Pop(); ok {
		t.Fatalf("Pop released %d after the drain ended", p.SequenceNumber)
	}
	push(b, 4, 5)
	wantSeqs(t, popAll(b), 3, 4, 5)

	// Drain on an empty buffer does not release the next packets early.
	b.Drain()
	push(b, 6)
	if _, ok := b.Pop(); ok {
		t.Fatal("Drain on an empty buffer released a later packet before depth")
	}
}

func TestOverflowDropsTheOldest(t *testing.T) {
	b := newBuffer(t, Config{Depth: 5, Capacity: 5})
	push(b, 1, 2, 3, 4, 5, 6)
	if b.Len() != 5 || b.Stats().Overflowed != 1 {
		t.Fatalf("len %d, stats %+v; want 5 held and 1 overflowed", b.Len(), b.Stats())
	}
	push(b, 1) // already dropped: it is late now
	if b.Len() != 5 || b.Stats().LateOrDuplicate != 1 {
		t.Fatalf("len %d, stats %+v; the dropped packet came back", b.Len(), b.Stats())
	}
	wantSeqs(t, popAll(b), 2, 3, 4, 5, 6)
}

func TestNewValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		ok   bool
	}{
		{"defaults", Config{Depth: 1, Capacity: 1}, true},
		{"depth equals capacity", Config{Depth: 50, Capacity: 50}, true},
		{"depth 0", Config{Depth: 0, Capacity: 1}, false},
		{"negative depth", Config{Depth: -1, Capacity: 1}, false},
		{"capacity below depth", Config{Depth: 3, Capacity: 2}, false},
		{"negative max dropout", Config{Depth: 1, Capacity: 1, MaxDropout: -1}, false},
		{"negative max misorder", Config{Depth: 1, Capacity: 1, MaxMisorder: -1}, false},
		{"windows reach half range", Config{Depth: 1, Capacity: 1, MaxDropout: 0x7000, MaxMisorder: 0x1000}, false},
		{"windows just below half range", Config{Depth: 1, Capacity: 1, MaxDropout: 0x7000, MaxMisorder: 0xFFF}, true},
		{"dropout below misorder plus capacity", Config{Depth: 1, Capacity: 11, MaxDropout: 110, MaxMisorder: 100}, false},
		{"dropout equals misorder plus capacity", Config{Depth: 1, Capacity: 10, MaxDropout: 110, MaxMisorder: 100}, true},
		{"capacity too large for the default dropout", Config{Depth: 1, Capacity: 2901}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, err := New(c.cfg)
			if c.ok && (err != nil || b == nil) {
				t.Fatalf("New(%+v) = %v, want a buffer", c.cfg, err)
			}
			if !c.ok && (err == nil || b != nil) {
				t.Fatalf("New(%+v) returned no error", c.cfg)
			}
		})
	}
}

func TestConcurrentPushAndPop(t *testing.T) {
	b := newBuffer(t, Config{Depth: 4, Capacity: 64})
	const n = 2000
	var wg sync.WaitGroup
	var out []uint16
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range n {
			b.Push(packet(uint16(i)))
		}
	}()
	go func() {
		defer wg.Done()
		for range 4 * n {
			if p, ok := b.Pop(); ok {
				out = append(out, p.SequenceNumber)
			}
		}
	}()
	wg.Wait()
	b.Drain()
	out = append(out, popAll(b)...)
	for i := 1; i < len(out); i++ {
		if !seqLess(out[i-1], out[i]) {
			t.Fatalf("release %d is %d after %d", i, out[i], out[i-1])
		}
	}
	s := b.Stats()
	if int(s.Popped)+int(s.Overflowed) != n || len(out) != int(s.Popped) {
		t.Fatalf("popped %d (stats %+v) of %d pushed", len(out), s, n)
	}
}

// FuzzBuffer feeds a random stream of operations and checks the invariants: the buffer never
// holds more than its capacity, the releases of one epoch are strictly increasing in serial
// order, and every pushed packet is accounted for exactly once.
func FuzzBuffer(f *testing.F) {
	f.Add([]byte{0x12, 0x40, 0x40, 0x40, 0x00, 0x00, 0x80, 0x40, 0x00})
	f.Add([]byte{0x03, 0xC0, 0x80, 0x00, 0xC1, 0x02, 0xC1, 0x03, 0x00, 0x3F, 0x00, 0x00})
	f.Add([]byte{0x00, 0x7F, 0x7F, 0x7F, 0x3E, 0x41, 0x55, 0x00, 0x00, 0x00})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 {
			return
		}
		depth := int(data[0]&3) + 1
		capacity := depth + int(data[0]>>2&7)
		misorder := int(data[0]>>5) + 1
		b, err := New(Config{Depth: depth, Capacity: capacity, MaxMisorder: misorder, MaxDropout: misorder + capacity + 20})
		if err != nil {
			t.Fatalf("valid config refused: %v", err)
		}
		var (
			last       uint16
			released   bool
			restarts   uint64
			resetDrops uint64
			next       uint16
		)
		ops := data[1:]
		for i := 0; i < len(ops); i++ {
			op := ops[i]
			switch {
			case op == 0x3F:
				b.Drain()
			case op == 0x3E:
				resetDrops += uint64(b.Len())
				b.Reset()
				released = false
			case op>>6 == 0:
				p, ok := b.Pop()
				if !ok {
					break
				}
				if released && !seqLess(last, p.SequenceNumber) {
					t.Fatalf("released %d after %d in one epoch", p.SequenceNumber, last)
				}
				last, released = p.SequenceNumber, true
			case op>>6 == 1:
				next++
				b.Push(packet(next))
			case op>>6 == 2:
				next += uint16(int(op&31) - 16)
				b.Push(packet(next))
			default:
				if i+2 < len(ops) {
					next = uint16(ops[i+1])<<8 | uint16(ops[i+2])
					i += 2
				}
				b.Push(packet(next))
			}
			s := b.Stats()
			if s.Restarts != restarts {
				// A restart starts a new epoch: its releases may go back.
				restarts, released = s.Restarts, false
			}
			if b.Len() > capacity {
				t.Fatalf("holds %d packets, capacity %d", b.Len(), capacity)
			}
			out := s.Popped + s.LateOrDuplicate + s.Outliers + s.Overflowed + s.DiscardedOnRestart + uint64(b.Len()) + resetDrops
			// The two packets of a restart are counted as outliers and are then held.
			if out != s.Pushed+2*s.Restarts {
				t.Fatalf("accounting: %+v, held %d, dropped by reset %d", s, b.Len(), resetDrops)
			}
		}
	})
}

func TestPushReportsWhetherThePacketWasInserted(t *testing.T) {
	check := func(t *testing.T, b *Buffer, seq uint16, want bool) {
		t.Helper()
		if got := b.Push(packet(seq)); got != want {
			t.Fatalf("Push(%d) = %v, want %v", seq, got, want)
		}
	}
	t.Run("in order and reordered are accepted", func(t *testing.T) {
		b := newBuffer(t, Config{Depth: 3, Capacity: 10})
		check(t, b, 1, true)
		check(t, b, 3, true)
		check(t, b, 2, true)
	})
	t.Run("nil is not accepted", func(t *testing.T) {
		b := newBuffer(t, Config{Depth: 1, Capacity: 1})
		if b.Push(nil) {
			t.Fatal("Push(nil) = true")
		}
	})
	t.Run("a duplicate of a held packet is not accepted", func(t *testing.T) {
		b := newBuffer(t, Config{Depth: 3, Capacity: 10})
		check(t, b, 1, true)
		check(t, b, 1, false)
	})
	t.Run("a late packet after release is not accepted", func(t *testing.T) {
		b := newBuffer(t, Config{Depth: 1, Capacity: 10})
		check(t, b, 5, true)
		popAll(b)
		check(t, b, 5, false)
		check(t, b, 4, false)
	})
	t.Run("the first outlier is not accepted, the second restarts and is", func(t *testing.T) {
		b := newBuffer(t, Config{Depth: 5, Capacity: 10, MaxMisorder: 2, MaxDropout: 100})
		check(t, b, 1, true)
		check(t, b, 5000, false)
		check(t, b, 5001, true)
	})
	t.Run("an overflow that drops the oldest accepts the new packet", func(t *testing.T) {
		b := newBuffer(t, Config{Depth: 2, Capacity: 2})
		check(t, b, 10, true)
		check(t, b, 11, true)
		check(t, b, 12, true)
		if b.Stats().Overflowed != 1 {
			t.Fatalf("stats %+v", b.Stats())
		}
	})
	t.Run("an overflow where the new packet is the oldest does not accept it", func(t *testing.T) {
		b := newBuffer(t, Config{Depth: 2, Capacity: 2, MaxMisorder: 5, MaxDropout: 100})
		check(t, b, 12, true) // the virtual reference is 6, so 8 is still ahead of it
		check(t, b, 13, true)
		check(t, b, 8, false) // 8 sorts before both held packets and is the one dropped
		if b.Stats().Overflowed != 1 || b.Len() != 2 {
			t.Fatalf("len %d, stats %+v", b.Len(), b.Stats())
		}
	})
}
