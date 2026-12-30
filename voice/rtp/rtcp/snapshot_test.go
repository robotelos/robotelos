// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package rtcp

import (
	"testing"
	"time"
)

func newStatsWithoutProbation(t *testing.T) *Stats {
	t.Helper()
	s, err := NewStats(StatsConfig{ClockRate: 8000, SkipProbation: true})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWithoutProbationThePacketsCountFromTheFirst(t *testing.T) {
	for name, first := range map[string]uint16{"from 1": 1, "from 0": 0, "over the wrap": 65530} {
		t.Run(name, func(t *testing.T) {
			s := newStatsWithoutProbation(t)
			for i := range uint16(10) {
				if i == 1 || i == 6 { // the second and the seventh of ten packets
					continue
				}
				s.Update(first+i, 7, uint32(i)*160, t0.Add(time.Duration(i)*20*time.Millisecond))
			}
			b := report(t, s, t0)
			// 2 of 10 lost: 2*256/10 = 51.
			if b.CumulativeLost != 2 || b.FractionLost != 51 || b.HighestSeq != uint32(first)+9 || b.Jitter != 0 {
				t.Fatalf("report %+v, want 2 lost, fraction 51, highest %d", b, uint32(first)+9)
			}
		})
	}
}

func TestWithoutProbationOnePacketIsAValidSource(t *testing.T) {
	s := newStatsWithoutProbation(t)
	s.Update(0, 7, 0, t0)
	if b := report(t, s, t0); b.SSRC != 7 || b.HighestSeq != 0 || b.CumulativeLost != 0 {
		t.Fatalf("report %+v, want SSRC 7 at 0 without loss", b)
	}
	s.Update(900, 8, 0, t0) // a new source counts at once too
	if b := report(t, s, t0); b.SSRC != 8 || b.HighestSeq != 900 || b.CumulativeLost != 0 {
		t.Fatalf("report %+v, want SSRC 8 at 900 without loss", b)
	}
}

func TestASnapshotLeavesTheIntervalOfTheReport(t *testing.T) {
	s := newStatsWithoutProbation(t)
	if got := s.Snapshot(); got != (Snapshot{}) {
		t.Fatalf("empty snapshot %+v", got)
	}
	for _, seq := range []uint16{1, 3, 4, 5, 6, 8, 9, 10} {
		s.Update(seq, 7, 0, t0)
	}
	s.Sent(160, 0, t0)
	want := Snapshot{Valid: true, SSRC: 7, Received: 8, Expected: 10, Lost: 2, PacketsSent: 1}
	for range 3 {
		got := s.Snapshot()
		got.Jitter = 0
		if got != want {
			t.Fatalf("snapshot %+v, want %+v", got, want)
		}
	}
	if b := report(t, s, t0); b.FractionLost != 51 || b.CumulativeLost != 2 {
		t.Fatalf("report %+v after snapshots, want fraction 51 of the whole interval", b)
	}
	if b := report(t, s, t0); b.FractionLost != 0 {
		t.Fatalf("second report %+v: the first one starts a new interval", b)
	}
	if got := s.Snapshot(); got.Lost != 2 || got.Expected != 10 {
		t.Fatalf("snapshot %+v after reports, want the figures of the whole stream", got)
	}
}

func TestASnapshotDuringProbationHasNoSource(t *testing.T) {
	s := newStats(t)
	s.Update(10, 7, 0, t0)
	if got := s.Snapshot(); got != (Snapshot{}) {
		t.Fatalf("snapshot %+v during probation, want none", got)
	}
}

func TestASnapshotHasTheJitterOfTheReport(t *testing.T) {
	s := newStatsWithoutProbation(t)
	s.Update(1, 7, 160, t0)
	s.Update(2, 7, 320, t0.Add(40*time.Millisecond)) // 20 ms late: 160 units, 160/16 = 10
	if got, b := s.Snapshot().Jitter, report(t, s, t0).Jitter; got != 10 || b != 10 {
		t.Fatalf("jitter %d in the snapshot and %d in the report, want 10", got, b)
	}
}
