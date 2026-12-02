// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

// Counts are the faults a SequenceChecker found.
type Counts struct {
	Lost       int64 // an event that never arrived
	Duplicates int64 // an event that arrived again
	Reordered  int64 // an event that arrived after one that came later
}

// Add sums two counts.
func (c Counts) Add(o Counts) Counts {
	return Counts{Lost: c.Lost + o.Lost, Duplicates: c.Duplicates + o.Duplicates, Reordered: c.Reordered + o.Reordered}
}

// SequenceChecker watches the events one follower receives from one sender, which numbers them
// 1, 2, 3 and so on. A fast wrong answer is not an improvement, so a run that loses, repeats or
// reorders an event is not valid, however good its latency. Not safe for concurrent use.
type SequenceChecker struct {
	next      uint64 // the sequence number expected next; zero means 1
	gaps      map[uint64]struct{}
	reordered int64
	dups      int64
}

// Observe records the arrival of event seq.
func (s *SequenceChecker) Observe(seq uint64) {
	if s.next == 0 {
		s.next = 1
	}
	switch {
	case seq == s.next:
		s.next++
	case seq > s.next:
		if s.gaps == nil {
			s.gaps = map[uint64]struct{}{}
		}
		for q := s.next; q < seq; q++ {
			s.gaps[q] = struct{}{}
		}
		s.next = seq + 1
	default:
		if _, ok := s.gaps[seq]; ok {
			delete(s.gaps, seq)
			s.reordered++
		} else {
			s.dups++
		}
	}
}

// Finish says what went wrong once the sender has sent sent events: a gap that was never filled
// and an event missing at the end are lost.
func (s *SequenceChecker) Finish(sent uint64) Counts {
	if s.next == 0 {
		s.next = 1
	}
	lost := int64(len(s.gaps))
	if received := s.next - 1; sent > received {
		lost += int64(sent - received)
	}
	return Counts{Lost: lost, Duplicates: s.dups, Reordered: s.reordered}
}
