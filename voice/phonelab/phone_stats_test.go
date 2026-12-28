// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
	"github.com/robotelos/robotelos/voice/rtp/rtcp"
)

// logRecords keeps the records of a logger.
type logRecords struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (l *logRecords) Enabled(context.Context, slog.Level) bool { return true }
func (l *logRecords) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recs = append(l.recs, r.Clone())
	return nil
}
func (l *logRecords) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logRecords) WithGroup(string) slog.Handler      { return l }

const statsMessage = "phone call media statistics"

// lines returns the attributes of each record with the statistics message.
func (l *logRecords) lines() []map[string]slog.Value {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]slog.Value
	for _, r := range l.recs {
		if r.Message != statsMessage {
			continue
		}
		if r.Level != slog.LevelInfo {
			panic("the statistics line is not at Info")
		}
		attrs := map[string]slog.Value{}
		r.Attrs(func(a slog.Attr) bool { attrs[a.Key] = a.Value; return true })
		out = append(out, attrs)
	}
	return out
}

// sendSeq sends audio packets with the given sequence numbers to the phone.
func (f *farEnd) sendSeq(to netip.AddrPort, seqs ...uint16) {
	f.t.Helper()
	payload := make([]byte, 160)
	for i := range payload {
		payload[i] = rtp.EncodePCMU(1000)
	}
	for _, s := range seqs {
		pkt := &packet.Packet{Version: 2, PayloadType: 0, SequenceNumber: s, Timestamp: uint32(s) * 160, SSRC: 7, Payload: payload}
		data, err := pkt.Marshal()
		if err != nil {
			f.t.Fatal(err)
		}
		if _, err := f.media.WriteToUDPAddrPort(data, to); err != nil {
			f.t.Fatal(err)
		}
	}
}

// statsRig is a dialed phone with a recording logger.
type statsRig struct {
	f     *farEnd
	logs  *logRecords
	phone *Phone
	media netip.AddrPort // the media address of the phone
}

func newStatsRig(t *testing.T, tune func(*PhoneConfig, *farEnd)) *statsRig {
	t.Helper()
	f := newIdleFarEnd(t, "")
	var ev events
	cfg := ev.config(f)
	r := &statsRig{f: f, logs: &logRecords{}}
	cfg.Log = slog.New(r.logs)
	if tune != nil {
		tune(&cfg, f)
	}
	f.start()
	r.phone = NewPhone(cfg)
	t.Cleanup(func() { _ = r.phone.Hangup(context.Background()) })
	if err := r.phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

// dropSome has the far end send packets 1..10 without 2 and 7 and waits until the phone counted 8.
func (r *statsRig) dropSome(t *testing.T) {
	t.Helper()
	_, r.media = r.f.next()
	r.f.sendSeq(r.media, 1, 3, 4, 5, 6, 8, 9, 10)
	eventually(t, "8 packets counted", func() bool {
		s, ok := r.phone.MediaStats()
		return ok && s.PacketsReceived == 8
	})
}

func attrInt(t *testing.T, line map[string]slog.Value, key string) int64 {
	t.Helper()
	v, ok := line[key]
	if !ok {
		t.Fatalf("the line has no %q: %v", key, line)
	}
	if v.Kind() == slog.KindUint64 {
		return int64(v.Uint64())
	}
	return v.Int64()
}

func TestHangupLogsTheMediaFiguresOnceAndMediaStatsAgree(t *testing.T) {
	r := newStatsRig(t, nil)
	r.dropSome(t)
	if got := len(r.logs.lines()); got != 0 {
		t.Fatalf("%d lines before Hangup", got)
	}
	if err := r.phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	lines := r.logs.lines()
	if len(lines) != 1 {
		t.Fatalf("%d lines, want 1", len(lines))
	}
	line := lines[0]
	stats, ok := r.phone.MediaStats()
	if !ok {
		t.Fatal("no media statistics after the call")
	}
	if stats.PacketsReceived != 8 || stats.PacketsLost != 2 {
		t.Fatalf("stats %+v, want 8 received and 2 lost", stats)
	}
	if line["call_id"].String() != r.phone.CallID() || r.phone.CallID() == "" {
		t.Errorf("call_id %v, want %q", line["call_id"], r.phone.CallID())
	}
	if attrInt(t, line, "packets_received") != 8 || attrInt(t, line, "packets_lost") != 2 {
		t.Errorf("line %v", line)
	}
	if uint32(attrInt(t, line, "packets_sent")) != stats.PacketsSent {
		t.Errorf("packets_sent %v, MediaStats %d", line["packets_sent"], stats.PacketsSent)
	}
	if got := line["fraction_lost"].Float64(); got != stats.FractionLost || got != 0.2 {
		t.Errorf("fraction_lost %v, MediaStats %v, want 0.2", got, stats.FractionLost)
	}
	if got := line["jitter"].Duration(); got != stats.Jitter {
		t.Errorf("jitter %v, MediaStats %v", got, stats.Jitter)
	}
	if line["complete"].Kind() != slog.KindBool || !line["complete"].Bool() {
		t.Errorf("complete %v, want true", line["complete"])
	}
	if err := r.phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(r.logs.lines()); n != 1 {
		t.Errorf("%d lines after a second Hangup, want 1", n)
	}
	if after, _ := r.phone.MediaStats(); after.PacketsReceived != 8 || after.PacketsLost != 2 {
		t.Errorf("stats after Done changed: %+v", after)
	}
}

func TestMediaStatsIsFalseWithoutAnEstablishedCall(t *testing.T) {
	f := newFarEnd(t, "486 Busy Here")
	var ev events
	cfg := ev.config(f)
	logs := &logRecords{}
	cfg.Log = slog.New(logs)
	never := NewPhone(cfg)
	if _, ok := never.MediaStats(); ok {
		t.Error("stats before a dial")
	}
	if err := never.Dial(t.Context()); err == nil {
		t.Fatal("the dial was refused")
	}
	if _, ok := never.MediaStats(); ok {
		t.Error("stats after a failed dial")
	}
	if err := never.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := never.MediaStats(); ok || len(logs.lines()) != 0 {
		t.Errorf("a failed dial gave stats or a line: %v", logs.lines())
	}
}

func TestHungUpWhileDialingHasNoMediaStats(t *testing.T) {
	f := &farEnd{t: t, sip: loopback(t), media: loopback(t), hold: make(chan struct{})}
	go f.serve()
	var ev events
	cfg := ev.config(f)
	logs := &logRecords{}
	cfg.Log = slog.New(logs)
	phone := NewPhone(cfg)
	dialed := make(chan error, 1)
	go func() { dialed <- phone.Dial(t.Context()) }()
	eventually(t, "the INVITE", func() bool { return f.count("INVITE") >= 1 })
	if err := phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(f.hold)
	if err := <-dialed; err == nil {
		t.Fatal("the dial should have failed")
	}
	if _, ok := phone.MediaStats(); ok || len(logs.lines()) != 0 {
		t.Errorf("stats or line after a hang-up while dialing: %v", logs.lines())
	}
}

func TestHangupWithoutALoggerDoesNotPanic(t *testing.T) {
	r := newStatsRig(t, func(cfg *PhoneConfig, _ *farEnd) { cfg.Log = nil })
	if err := r.phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.phone.MediaStats(); !ok {
		t.Error("no stats")
	}
}

func TestACallEndedByTheMediaTimeoutStillLogsTheFigures(t *testing.T) {
	r := newStatsRig(t, func(cfg *PhoneConfig, _ *farEnd) { cfg.MediaTimeout = 100 * time.Millisecond })
	eventually(t, "the BYE of the phone", func() bool { return r.f.count("BYE") == 1 })
	if err := r.phone.Hangup(t.Context()); !errors.Is(err, ErrMediaInactive) {
		t.Fatalf("hang-up: %v", err)
	}
	lines := r.logs.lines()
	if len(lines) != 1 {
		t.Fatalf("%d lines, want 1", len(lines))
	}
	if lines[0]["call_id"].String() != r.phone.CallID() {
		t.Errorf("call_id %v", lines[0]["call_id"])
	}
	if !lines[0]["complete"].Bool() {
		t.Error("complete=false after a call that ended")
	}
	if _, ok := r.phone.MediaStats(); !ok {
		t.Error("no stats")
	}
}

func TestHangupGivenUpByTheContextLogsAnIncompleteLine(t *testing.T) {
	hold := make(chan struct{})
	r := newStatsRig(t, func(_ *PhoneConfig, f *farEnd) { f.holdBye.Store(&hold) })
	t.Cleanup(func() { close(hold) })
	r.dropSome(t)
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if err := r.phone.Hangup(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hang-up: %v, want the deadline", err)
	}
	lines := r.logs.lines()
	if len(lines) != 1 {
		t.Fatalf("%d lines, want 1", len(lines))
	}
	if v, ok := lines[0]["complete"]; !ok || v.Kind() != slog.KindBool || v.Bool() {
		t.Errorf("complete %v, want false", v)
	}
	if attrInt(t, lines[0], "packets_received") != 8 {
		t.Errorf("line %v", lines[0])
	}
}

func TestACallTheFarEndEndedLogsAtTheLaterHangup(t *testing.T) {
	r := newStatsRig(t, nil)
	r.dropSome(t)
	r.f.hangUp()
	eventually(t, "the call ended", func() bool { return r.phone.Speak(t.Context(), make([]int16, 480)) != nil })
	if n := len(r.logs.lines()); n != 0 {
		t.Fatalf("%d lines before Hangup", n)
	}
	if err := r.phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	lines := r.logs.lines()
	if len(lines) != 1 || attrInt(t, lines[0], "packets_received") != 8 || !lines[0]["complete"].Bool() {
		t.Errorf("lines %v", lines)
	}
}

// sendReports sends n separate sender reports of the far end to the phone, from its audio socket.
func (f *farEnd) sendReports(to netip.AddrPort, n int) {
	f.t.Helper()
	for i := range n {
		data, err := rtcp.BuildSR(rtcp.SR{SSRC: 7, NTPTime: uint64(i+1) << 16})
		if err != nil {
			f.t.Fatal(err)
		}
		if _, err := f.media.WriteToUDPAddrPort(data, to); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestTheLineSaysCodecMuxAndRTCPReceivedAndAgreesWithMediaStats(t *testing.T) {
	r := newStatsRig(t, func(_ *PhoneConfig, f *farEnd) { f.codec, f.mux = "PCMA", true })
	_, r.media = r.f.next()
	r.f.sendSeq(r.media, 1, 2)
	r.f.sendReports(r.media, 4)
	eventually(t, "four RTCP packets counted", func() bool {
		s, ok := r.phone.MediaStats()
		return ok && s.RTCPReceived == 4
	})
	if err := r.phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	lines := r.logs.lines()
	if len(lines) != 1 {
		t.Fatalf("%d lines, want 1", len(lines))
	}
	line := lines[0]
	stats, _ := r.phone.MediaStats()
	if stats.Codec != "PCMA" || !stats.RTCPMux || stats.RTCPReceived != 4 {
		t.Fatalf("stats %+v, want PCMA, mux and 4 RTCP packets", stats)
	}
	if line["codec"].Kind() != slog.KindString || line["codec"].String() != stats.Codec {
		t.Errorf("codec %v, MediaStats %q", line["codec"], stats.Codec)
	}
	if line["rtcp_mux"].Kind() != slog.KindBool || line["rtcp_mux"].Bool() != stats.RTCPMux {
		t.Errorf("rtcp_mux %v, MediaStats %v", line["rtcp_mux"], stats.RTCPMux)
	}
	if got := attrInt(t, line, "rtcp_received"); got != int64(stats.RTCPReceived) {
		t.Errorf("rtcp_received %d, MediaStats %d", got, stats.RTCPReceived)
	}
}

func TestTheLineOfACallWithoutMuxAndRTCPSaysSo(t *testing.T) {
	r := newStatsRig(t, nil) // the default far end: PCMU, no rtcp-mux
	r.dropSome(t)
	if err := r.phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	lines := r.logs.lines()
	if len(lines) != 1 {
		t.Fatalf("%d lines, want 1", len(lines))
	}
	if lines[0]["codec"].String() != "PCMU" || lines[0]["rtcp_mux"].Kind() != slog.KindBool || lines[0]["rtcp_mux"].Bool() {
		t.Errorf("line %v, want PCMU without mux", lines[0])
	}
	if got := attrInt(t, lines[0], "rtcp_received"); got != 0 {
		t.Errorf("rtcp_received %d, want 0", got)
	}
}
