// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package rtcp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// t0 is a fixed arrival time; no test reads the wall clock.
var t0 = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

func newStats(t *testing.T) *Stats {
	t.Helper()
	s, err := NewStats(StatsConfig{ClockRate: 8000})
	if err != nil {
		t.Fatalf("NewStats: %v", err)
	}
	return s
}

func report(t *testing.T, s *Stats, now time.Time) ReportBlock {
	t.Helper()
	b, ok := s.Report(now)
	if !ok {
		t.Fatal("Report: the source is not valid")
	}
	return b
}

func TestNewStatsRefusesZeroClockRate(t *testing.T) {
	if s, err := NewStats(StatsConfig{}); err == nil || s != nil {
		t.Fatal("NewStats accepted a zero clock rate")
	}
}

// The arrivals and timestamps are those of RFC 3550 A.8 at 8000 Hz. The first packet is on
// probation and does not count. The others arrive at 20, 50 and 60 ms with timestamps 160
// apart (20 ms), so the transit times in timestamp units are T-1000, T-920 and T-1000 for an
// origin T. The differences are 80 and 80. In the integer form J += |D| - ((J+8)>>4) with J
// scaled by 16: J = 0 + 80 - 0 = 80, then J = 80 + 80 - 5 = 155; the report holds 155>>4 = 9.
// (The float form: 80/16 = 5, then 5 + (80-5)/16 = 9.6875.)
func TestJitterMatchesTheRFCFormula(t *testing.T) {
	cases := []struct {
		name   string
		start  uint32        // RTP timestamp of the first packet
		offset time.Duration // arrival of the counted packets after the first one
	}{
		{"no wrap", 1000, 0},
		{"timestamp wraps before the first counted packet", 1<<32 - 100, 0},
		{"timestamp wraps between counted packets", 1<<32 - 400, 0},
		// 536870 s at 8000 Hz is 4294960000 units: the arrival clock wraps 2^32 between packets.
		{"arrival clock wraps", 1000, 536870 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStats(t)
			s.Update(100, 7, c.start, t0)
			for i, at := range []time.Duration{20, 50, 60} {
				s.Update(uint16(101+i), 7, c.start+uint32(160*(i+1)), t0.Add(c.offset+at*time.Millisecond))
			}
			if got := report(t, s, t0).Jitter; got != 9 {
				t.Fatalf("jitter = %d, want 9", got)
			}
		})
	}
}

// lossyStream sends seq 0 (probation) and 1..100 without the ten numbers 11..20: 100 expected, 90 received.
func lossyStream(s *Stats) {
	for seq := range uint16(101) {
		if seq > 10 && seq <= 20 {
			continue
		}
		s.Update(seq, 7, uint32(seq)*160, t0.Add(time.Duration(seq)*20*time.Millisecond))
	}
}

func TestFractionLostIsStableAcrossBuilds(t *testing.T) {
	s := newStats(t)
	lossyStream(s)
	block := report(t, s, t0)
	// 10 of 100 lost: 10*256/100 = 25 (25/256 is 9.8 percent).
	if block.FractionLost != 25 || block.CumulativeLost != 10 || block.HighestSeq != 100 {
		t.Fatalf("report %+v, want fraction 25, lost 10, highest 100", block)
	}
	first, err := BuildRR(RR{SSRC: 1, Reports: []ReportBlock{block}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildRR(RR{SSRC: 1, Reports: []ReportBlock{block}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("two builds of the same report differ")
	}
	for _, raw := range [][]byte{first, second} {
		got := parseOnly(t, raw).(RR).Reports[0]
		if got.FractionLost != 25 || got.CumulativeLost != 10 {
			t.Fatalf("parsed %+v", got)
		}
	}
	// The next interval has no packets: no fraction lost, the cumulative loss stays.
	if next := report(t, s, t0); next.FractionLost != 0 || next.CumulativeLost != 10 {
		t.Fatalf("next interval %+v", next)
	}
}

func TestNoLossReportsZero(t *testing.T) {
	s := newStats(t)
	for seq := range uint16(50) {
		s.Update(seq, 7, uint32(seq)*160, t0)
	}
	if b := report(t, s, t0); b.FractionLost != 0 || b.CumulativeLost != 0 {
		t.Fatalf("report %+v, want no loss", b)
	}
}

func TestDuplicatesMakeCumulativeLossNegative(t *testing.T) {
	s := newStats(t)
	for seq := range uint16(11) {
		s.Update(seq, 7, 0, t0)
	}
	for _, seq := range []uint16{9, 10, 8} {
		s.Update(seq, 7, 0, t0)
	}
	b := report(t, s, t0)
	// base 1, highest 10: 10 expected, 13 received.
	if b.CumulativeLost != -3 || b.FractionLost != 0 {
		t.Fatalf("report %+v, want lost -3 and fraction 0", b)
	}
	got := parseOnly(t, mustBuild(BuildRR(RR{SSRC: 1, Reports: []ReportBlock{b}}))).(RR).Reports[0]
	if got.CumulativeLost != -3 {
		t.Fatalf("round trip of -3 gave %d", got.CumulativeLost)
	}
}

func TestCumulativeLossClampsTo24Bits(t *testing.T) {
	s := newStats(t)
	s.Update(0, 7, 0, t0)
	s.Update(1, 7, 0, t0)
	seq := uint16(1)
	for range 3000 {
		seq += 2999 // within MAX_DROPOUT: 2998 lost each time
		s.Update(seq, 7, 0, t0)
	}
	if b := report(t, s, t0); b.CumulativeLost != maxLost {
		t.Fatalf("cumulative lost %d, want %d", b.CumulativeLost, maxLost)
	}
}

func TestSequenceWrapCountsCycles(t *testing.T) {
	s := newStats(t)
	for _, seq := range []uint16{65533, 65534, 65535, 0, 1} {
		s.Update(seq, 7, 0, t0)
	}
	b := report(t, s, t0)
	if b.HighestSeq != 1<<16+1 || b.CumulativeLost != 0 {
		t.Fatalf("report %+v, want highest 65537 and no loss", b)
	}
}

func TestProbation(t *testing.T) {
	s := newStats(t)
	s.Update(10, 7, 0, t0)
	if _, ok := s.Report(t0); ok {
		t.Fatal("one packet made the source valid")
	}
	s.Update(12, 7, 0, t0) // not in sequence: probation starts again from 12
	if _, ok := s.Report(t0); ok {
		t.Fatal("two packets out of sequence made the source valid")
	}
	s.Update(13, 7, 0, t0)
	b := report(t, s, t0)
	if b.HighestSeq != 13 || b.CumulativeLost != 0 || b.SSRC != 7 {
		t.Fatalf("report %+v", b)
	}
}

func TestLargeJumpRestartsAfterTwoPackets(t *testing.T) {
	s := newStats(t)
	for seq := range uint16(6) {
		s.Update(seq, 7, 0, t0)
	}
	s.Update(20000, 7, 0, t0)
	if b := report(t, s, t0); b.HighestSeq != 5 {
		t.Fatalf("one jump moved the state: %+v", b)
	}
	s.Update(20001, 7, 0, t0)
	b := report(t, s, t0)
	if b.HighestSeq != 20001 || b.CumulativeLost != 0 || b.FractionLost != 0 {
		t.Fatalf("after the restart %+v, want highest 20001 and no loss", b)
	}
	s.Update(20002, 7, 0, t0)
	if b := report(t, s, t0); b.CumulativeLost != 0 {
		t.Fatalf("after the restart %+v", b)
	}
}

func TestNewSSRCRestartsWithProbation(t *testing.T) {
	s := newStats(t)
	for seq := range uint16(5) {
		s.Update(seq, 7, 0, t0)
	}
	s.ReceivedSR(1<<32, t0)
	s.Update(900, 8, 0, t0)
	if _, ok := s.Report(t0); ok {
		t.Fatal("the new SSRC is valid after one packet")
	}
	s.Update(901, 8, 0, t0)
	b := report(t, s, t0)
	if b.SSRC != 8 || b.HighestSeq != 901 || b.LastSR != 0 || b.DelaySinceSR != 0 {
		t.Fatalf("report %+v, want SSRC 8 at 901 without the old SR", b)
	}
}

func TestDelaySinceLastSR(t *testing.T) {
	s := newStats(t)
	s.Update(1, 7, 0, t0)
	s.Update(2, 7, 0, t0)
	s.ReceivedSR(0x0123456789ABCDEF, t0)
	b := report(t, s, t0.Add(1500*time.Millisecond))
	// LSR is the middle 32 bits of the NTP time; 1.5 s is 1.5*65536 = 98304 units.
	if b.LastSR != 0x456789AB || b.DelaySinceSR != 98304 {
		t.Fatalf("LSR %#x DLSR %d, want 0x456789ab and 98304", b.LastSR, b.DelaySinceSR)
	}
	if b := report(t, s, t0.Add(-time.Second)); b.DelaySinceSR != 0 {
		t.Fatalf("a clock going back gave DLSR %d", b.DelaySinceSR)
	}
	if b := report(t, s, t0.Add(1<<16*time.Second)); b.DelaySinceSR != 1<<32-1 {
		t.Fatalf("a delay beyond 32 bits gave DLSR %d", b.DelaySinceSR)
	}
}

func TestSenderInfo(t *testing.T) {
	s := newStats(t)
	if info := s.SenderInfo(t0); info.PacketCount != 0 || info.RTPTime != 0 || info.NTPTime != NTPTime(t0) {
		t.Fatalf("empty sender info %+v", info)
	}
	s.Sent(160, 1000, t0)
	s.Sent(160, 1160, t0.Add(20*time.Millisecond))
	info := s.SenderInfo(t0.Add(30 * time.Millisecond))
	// 10 ms after the last packet at 8000 Hz is 80 units.
	want := SenderInfo{NTPTime: NTPTime(t0.Add(30 * time.Millisecond)), RTPTime: 1240, PacketCount: 2, OctetCount: 320}
	if info != want {
		t.Fatalf("sender info %+v, want %+v", info, want)
	}
}

func TestNTPTime(t *testing.T) {
	// 1970-01-01 is 2208988800 s after 1900-01-01; half a second is the fraction 0x80000000.
	if got := NTPTime(time.Unix(0, 500_000_000)); got != 2208988800<<32|0x80000000 {
		t.Fatalf("NTPTime = %#x", got)
	}
}

func TestStatsConcurrentUse(t *testing.T) {
	s := newStats(t)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := range 1000 {
			s.Update(uint16(i), 7, uint32(i)*160, t0.Add(time.Duration(i)*20*time.Millisecond))
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 1000 {
			s.Sent(160, uint32(i)*160, t0)
			s.ReceivedSR(uint64(i), t0)
		}
	}()
	go func() {
		defer wg.Done()
		for range 1000 {
			s.Report(t0)
			s.SenderInfo(t0)
		}
	}()
	wg.Wait()
	if b := report(t, s, t0); b.HighestSeq != 999 {
		t.Fatalf("highest %d, want 999", b.HighestSeq)
	}
}

func mustBuild(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func parseOnly(t *testing.T, data []byte) Packet {
	t.Helper()
	packets, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(packets) != 1 {
		t.Fatalf("Parse returned %d packets, want 1", len(packets))
	}
	return packets[0]
}

func TestBuildParseRoundTrips(t *testing.T) {
	blocks := []ReportBlock{
		{SSRC: 1, FractionLost: 25, CumulativeLost: 10, HighestSeq: 65537, Jitter: 9, LastSR: 0x456789AB, DelaySinceSR: 98304},
		{SSRC: 2, CumulativeLost: -3},
		{SSRC: 3, CumulativeLost: maxLost},
		{SSRC: 4, CumulativeLost: minLost},
	}
	sender := SR{SSRC: 5, NTPTime: 1 << 40, RTPTime: 7, PacketCount: 8, OctetCount: 9}
	fir := FIR{SenderSSRC: 1, Requests: []FIRRequest{{SSRC: 2, Seq: 3}, {SSRC: 4, Seq: 5}}}
	cases := []struct {
		name  string
		data  []byte
		want  Packet
		bytes int
	}{
		{"SR without blocks", mustBuild(BuildSR(sender)), sender, 28},
		{"SR with blocks", mustBuild(BuildSR(SR{SSRC: 5, Reports: blocks})), SR{SSRC: 5, Reports: blocks}, 28 + 4*24},
		{"RR without blocks", mustBuild(BuildRR(RR{SSRC: 6})), RR{SSRC: 6}, 8},
		{"RR with blocks", mustBuild(BuildRR(RR{SSRC: 6, Reports: blocks[:1]})), RR{SSRC: 6, Reports: blocks[:1]}, 32},
		{"SDES", mustBuild(BuildSDES(9, "user@host")), SDES{Chunks: []Chunk{{SSRC: 9, CNAME: "user@host"}}}, 20},
		{"SDES whose end item needs one more word", mustBuild(BuildSDES(9, "ab")), SDES{Chunks: []Chunk{{SSRC: 9, CNAME: "ab"}}}, 16},
		{"BYE", mustBuild(BuildBYE(BYE{Sources: []uint32{1, 2}})), BYE{Sources: []uint32{1, 2}}, 12},
		{"BYE with a reason", mustBuild(BuildBYE(BYE{Sources: []uint32{1}, Reason: "bye"})), BYE{Sources: []uint32{1}, Reason: "bye"}, 12},
		{"BYE with a longer reason", mustBuild(BuildBYE(BYE{Sources: []uint32{1}, Reason: "done"})), BYE{Sources: []uint32{1}, Reason: "done"}, 16},
		{"PLI", BuildPLI(PLI{SenderSSRC: 1, MediaSSRC: 2}), PLI{SenderSSRC: 1, MediaSSRC: 2}, 12},
		{"FIR", mustBuild(BuildFIR(fir)), fir, 28},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if len(c.data) != c.bytes {
				t.Fatalf("built %d bytes, want %d", len(c.data), c.bytes)
			}
			if got := (int(binary.BigEndian.Uint16(c.data[2:4])) + 1) * 4; got != len(c.data) {
				t.Fatalf("length field says %d bytes, built %d", got, len(c.data))
			}
			if got := parseOnly(t, c.data); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("parsed %#v, want %#v", got, c.want)
			}
		})
	}
}

func TestBuildDoesNotChangeItsInput(t *testing.T) {
	reports := []ReportBlock{{SSRC: 1, FractionLost: 3}}
	sr := SR{SSRC: 1, Reports: reports}
	if _, err := BuildSR(sr); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildRR(RR{SSRC: 1, Reports: reports}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sr, SR{SSRC: 1, Reports: []ReportBlock{{SSRC: 1, FractionLost: 3}}}) {
		t.Fatalf("BuildSR changed its input: %+v", sr)
	}
}

func TestBuildRefusesWhatDoesNotFit(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"32 report blocks in an SR", second(BuildSR(SR{Reports: make([]ReportBlock, 32)}))},
		{"32 report blocks in an RR", second(BuildRR(RR{Reports: make([]ReportBlock, 32)}))},
		{"loss above 24 bits", second(BuildRR(RR{Reports: []ReportBlock{{CumulativeLost: maxLost + 1}}}))},
		{"loss below 24 bits", second(BuildSR(SR{Reports: []ReportBlock{{CumulativeLost: minLost - 1}}}))},
		{"empty CNAME", second(BuildSDES(1, ""))},
		{"CNAME of 256 bytes", second(BuildSDES(1, strings.Repeat("a", 256)))},
		{"32 BYE sources", second(BuildBYE(BYE{Sources: make([]uint32, 32)}))},
		{"BYE reason of 256 bytes", second(BuildBYE(BYE{Reason: strings.Repeat("a", 256)}))},
		{"FIR without a request", second(BuildFIR(FIR{}))},
		{"FIR beyond the length field", second(BuildFIR(FIR{Requests: make([]FIRRequest, 0x8000)}))},
	}
	for _, c := range cases {
		if c.err == nil {
			t.Errorf("%s: no error", c.name)
		}
	}
}

func second(_ []byte, err error) error { return err }

func TestParseCompound(t *testing.T) {
	sr := mustBuild(BuildSR(SR{SSRC: 1, NTPTime: 2, Reports: []ReportBlock{{SSRC: 3, CumulativeLost: -1}}}))
	sdes := mustBuild(BuildSDES(1, "cname"))
	app := []byte{0x83, 204, 0, 2, 'n', 'a', 'm', 'e', 1, 2, 3, 4} // APP, subtype 3: not read by this package
	pli := BuildPLI(PLI{SenderSSRC: 1, MediaSSRC: 9})
	packets, err := Parse(bytes.Join([][]byte{sr, sdes, app, pli}, nil))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []Packet{
		SR{SSRC: 1, NTPTime: 2, Reports: []ReportBlock{{SSRC: 3, CumulativeLost: -1}}},
		SDES{Chunks: []Chunk{{SSRC: 1, CNAME: "cname"}}},
		Raw{Type: 204, Count: 3, Payload: []byte{'n', 'a', 'm', 'e', 1, 2, 3, 4}},
		PLI{SenderSSRC: 1, MediaSSRC: 9},
	}
	if !reflect.DeepEqual(packets, want) {
		t.Fatalf("parsed %#v\nwant %#v", packets, want)
	}
}

func TestParseReadsSDESItemsAndPadding(t *testing.T) {
	// Two chunks: the first has a NAME item (2) before its CNAME, the second only a CNAME.
	body := []byte{
		0, 0, 0, 1, 2, 1, 'n', 1, 2, 'a', 'b', 0, // chunk 1: 12 bytes
		0, 0, 0, 2, 1, 1, 'c', 0, // chunk 2: 8 bytes
	}
	data := append([]byte{0x82, TypeSDES, 0, byte(len(body) / 4)}, body...)
	want := SDES{Chunks: []Chunk{{SSRC: 1, CNAME: "ab"}, {SSRC: 2, CNAME: "c"}}}
	if got := parseOnly(t, data); !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed %#v, want %#v", got, want)
	}
	// The same RR with four bytes of padding.
	padded := []byte{0xA0, TypeRR, 0, 2, 0, 0, 0, 5, 0, 0, 0, 4}
	if got := parseOnly(t, padded); !reflect.DeepEqual(got, RR{SSRC: 5}) {
		t.Fatalf("padded RR parsed as %#v", got)
	}
	// A payload-specific feedback FMT that is not PLI or FIR stays raw.
	other := []byte{0x8F, TypePSFB, 0, 2, 0, 0, 0, 1, 0, 0, 0, 2}
	if got := parseOnly(t, other); !reflect.DeepEqual(got, Raw{Type: TypePSFB, Count: 15, Payload: []byte{0, 0, 0, 1, 0, 0, 0, 2}}) {
		t.Fatalf("FMT 15 parsed as %#v", got)
	}
}

func TestParseRefusesBrokenInput(t *testing.T) {
	pli := BuildPLI(PLI{SenderSSRC: 1, MediaSSRC: 2})
	cases := []struct {
		name      string
		data      []byte
		truncated bool
	}{
		{"empty", nil, false},
		{"header cut short", []byte{0x80, TypeRR, 0}, true},
		{"version 1", []byte{0x40, TypeRR, 0, 1, 0, 0, 0, 1}, false},
		{"version 0", []byte{0x00, TypeRR, 0, 1, 0, 0, 0, 1}, false},
		{"length runs past the data", []byte{0x80, TypeRR, 0, 2, 0, 0, 0, 1}, false},
		{"length 0xFFFF", []byte{0x80, TypeRR, 0xFF, 0xFF, 0, 0, 0, 1}, false},
		{"SR without sender info", []byte{0x80, TypeSR, 0, 1, 0, 0, 0, 1}, true},
		{"SR with a missing block", append([]byte{0x81, TypeSR, 0, 6}, make([]byte, 24)...), true},
		{"RR without SSRC", []byte{0x80, TypeRR, 0, 0}, true},
		{"RR with two blocks and one present", append([]byte{0x82, TypeRR, 0, 7}, make([]byte, 28)...), true},
		{"SDES chunk without SSRC", []byte{0x81, TypeSDES, 0, 0}, true},
		{"SDES chunk without an end item", []byte{0x81, TypeSDES, 0, 1, 0, 0, 0, 1}, true},
		{"SDES item longer than the body", []byte{0x81, TypeSDES, 0, 2, 0, 0, 0, 1, 1, 9, 'a', 0}, true},
		{"SDES item without a length", []byte{0x81, TypeSDES, 0, 2, 0, 0, 0, 1, 2, 1, 'a', 1}, true},
		{"BYE with fewer sources than counted", []byte{0x82, TypeBYE, 0, 1, 0, 0, 0, 1}, true},
		{"BYE reason longer than the body", []byte{0x81, TypeBYE, 0, 2, 0, 0, 0, 1, 9, 'a', 'b', 'c'}, true},
		{"PLI without media SSRC", []byte{0x81, TypePSFB, 0, 1, 0, 0, 0, 1}, true},
		{"FIR without a request", []byte{0x84, TypePSFB, 0, 2, 0, 0, 0, 1, 0, 0, 0, 0}, true},
		{"FIR with half a request", []byte{0x84, TypePSFB, 0, 3, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 2}, true},
		{"padding bit without a body", []byte{0xA0, TypeRR, 0, 0}, false},
		{"padding of zero bytes", []byte{0xA0, TypeRR, 0, 1, 0, 0, 0, 0}, false},
		{"padding longer than the body", []byte{0xA0, TypeRR, 0, 1, 0, 0, 0, 5}, false},
		{"valid packet then a cut header", append(append([]byte(nil), pli...), 0x80, TypeRR), true},
		{"valid packet then a wrong version", append(append([]byte(nil), pli...), 0xC0, TypeRR, 0, 0), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			packets, err := Parse(c.data)
			if err == nil {
				t.Fatalf("Parse returned %#v and no error", packets)
			}
			if packets != nil {
				t.Fatalf("Parse returned packets with an error: %#v", packets)
			}
			if c.truncated != errors.Is(err, errTruncated) {
				t.Fatalf("error %q: truncated is %v, want %v", err, errors.Is(err, errTruncated), c.truncated)
			}
			if !strings.HasPrefix(err.Error(), "rtcp: ") {
				t.Fatalf("error %q lacks the package context", err)
			}
		})
	}
}

// FuzzParse checks that Parse never panics, and that every SR, RR, PLI and FIR it reads
// builds back to bytes that parse to the same value.
func FuzzParse(f *testing.F) {
	f.Add(mustBuild(BuildSR(SR{SSRC: 1, Reports: []ReportBlock{{SSRC: 2, CumulativeLost: -5}}})))
	f.Add(append(mustBuild(BuildRR(RR{SSRC: 1})), mustBuild(BuildSDES(1, "x"))...))
	f.Add(mustBuild(BuildBYE(BYE{Sources: []uint32{1}, Reason: "r"})))
	f.Add(BuildPLI(PLI{SenderSSRC: 1, MediaSSRC: 2}))
	f.Add(mustBuild(BuildFIR(FIR{SenderSSRC: 1, Requests: []FIRRequest{{SSRC: 2, Seq: 1}}})))
	f.Add([]byte{0xA0, TypeRR, 0, 2, 0, 0, 0, 5, 0, 0, 0, 4})
	f.Fuzz(func(t *testing.T, data []byte) {
		packets, err := Parse(data)
		if err != nil {
			if packets != nil {
				t.Fatal("packets returned with an error")
			}
			return
		}
		for _, p := range packets {
			var raw []byte
			switch v := p.(type) {
			case SR:
				raw, err = BuildSR(v)
			case RR:
				raw, err = BuildRR(v)
			case PLI:
				raw = BuildPLI(v)
			case FIR:
				raw, err = BuildFIR(v)
			default:
				continue
			}
			if err != nil {
				t.Fatalf("rebuild of %#v: %v", p, err)
			}
			again, err := Parse(raw)
			if err != nil || len(again) != 1 || !reflect.DeepEqual(again[0], p) {
				t.Fatalf("rebuild of %#v parsed as %#v, %v", p, again, err)
			}
		}
	})
}
