// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp/rtcp"
)

// compound is one RTCP datagram of the phone.
type compound struct {
	from    netip.AddrPort
	packets []rtcp.Packet // nil when the datagram is malformed
}

// block returns the report block of the SR or RR that the compound begins with.
func (c compound) block() (b rtcp.ReportBlock, ok bool) {
	if len(c.packets) == 0 {
		return b, false
	}
	var blocks []rtcp.ReportBlock
	switch p := c.packets[0].(type) {
	case rtcp.SR:
		blocks = p.Reports
	case rtcp.RR:
		blocks = p.Reports
	}
	if len(blocks) != 1 {
		return b, false
	}
	return blocks[0], true
}

func (c compound) bye() (b rtcp.BYE, ok bool) {
	for _, p := range c.packets {
		if b, ok = p.(rtcp.BYE); ok {
			return b, true
		}
	}
	return b, false
}

// inbox keeps every datagram that arrives at one socket of the far end, RTP and RTCP apart.
type inbox struct {
	conn *net.UDPConn

	mu   sync.Mutex
	rtp  []packet.Packet
	rtcp []compound
	from netip.AddrPort // where the first RTP packet came from
}

func collect(conn *net.UDPConn) *inbox {
	in := &inbox{conn: conn}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := conn.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			data := slices.Clone(buf[:n])
			in.mu.Lock()
			if n > 1 && data[1] >= 192 && data[1] <= 223 {
				packets, _ := rtcp.Parse(data)
				in.rtcp = append(in.rtcp, compound{unmapped(from), packets})
			} else {
				var pkt packet.Packet
				_ = pkt.Unmarshal(data)
				if len(in.rtp) == 0 {
					in.from = unmapped(from)
				}
				in.rtp = append(in.rtp, pkt)
			}
			in.mu.Unlock()
		}
	}()
	return in
}

func (in *inbox) reports() []compound {
	in.mu.Lock()
	defer in.mu.Unlock()
	return slices.Clone(in.rtcp)
}

func (in *inbox) packets() []packet.Packet {
	in.mu.Lock()
	defer in.mu.Unlock()
	return slices.Clone(in.rtp)
}

// final waits for the compound with the BYE and returns it.
func (in *inbox) final(t *testing.T) (last compound) {
	t.Helper()
	eventually(t, "an RTCP BYE", func() bool {
		all := in.reports()
		if len(all) == 0 {
			return false
		}
		last = all[len(all)-1]
		_, ok := last.bye()
		return ok
	})
	return last
}

// adjacent returns two sockets of the far end on neighboring ports: the audio, and the port of its RTCP without rtcp-mux.
func adjacent(t *testing.T) (media, next *net.UDPConn) {
	t.Helper()
	for range 100 {
		first, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		second, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: first.LocalAddr().(*net.UDPAddr).Port + 1})
		if err != nil {
			_ = first.Close()
			continue
		}
		t.Cleanup(func() { _, _ = first.Close(), second.Close() })
		return first, second
	}
	t.Fatal("no two free neighboring ports")
	return nil, nil
}

// rtcpRig is a call whose far end keeps what arrives at its audio port, at the port above it and at a third one.
type rtcpRig struct {
	*testing.T
	p                  *sipPeer
	phone              *Phone
	rec                *recorder
	call               *Call
	media, next, other *inbox
	logs               *logBuffer     // the log of the phone, one JSON object a line
	to                 netip.AddrPort // the audio socket of the phone
}

// never is an interval that does not end within a test: only the end of the call sends a report.
const never = time.Hour

func newRTCPRig(t *testing.T, interval time.Duration, answer func(b *behavior, other int)) *rtcpRig {
	t.Helper()
	media, next := adjacent(t)
	other := loopback(t)
	r := &rtcpRig{T: t, media: collect(media), next: collect(next), other: collect(other), p: newSIPPeerOn(t, media)}
	b := behavior{inviteStatus: "200 OK", events: "101"}
	if answer != nil {
		answer(&b, other.LocalAddr().(*net.UDPAddr).Port)
	}
	r.p.behave(b)
	r.phone, r.rec = testPhone(t, r.p)
	r.phone.reportInterval = interval
	r.logs = &logBuffer{}
	r.phone.cfg.Log = slog.New(slog.NewJSONHandler(r.logs, nil))
	r.call = dial(t, r.phone)
	eventually(t, "the first packet of the phone", func() bool { return len(r.media.packets()) > 0 })
	r.media.mu.Lock()
	r.to = r.media.from
	r.media.mu.Unlock()
	return r
}

// send writes datagrams of the far end from its audio socket.
func (r *rtcpRig) send(datagrams ...[]byte) { r.sendFrom(r.media, datagrams...) }

func (r *rtcpRig) sendFrom(from *inbox, datagrams ...[]byte) {
	r.Helper()
	for _, d := range datagrams {
		if _, err := from.conn.WriteToUDPAddrPort(d, r.to); err != nil {
			r.Fatal(err)
		}
	}
}

// received waits until the phone has counted n packets of the far end.
func (r *rtcpRig) received(n uint32) {
	r.Helper()
	eventually(r.T, fmt.Sprintf("%d packets counted", n), func() bool { return r.call.MediaStats().PacketsReceived == n })
}

func (r *rtcpRig) hangup() {
	r.Helper()
	if err := r.call.Hangup(r.Context()); err != nil {
		r.Fatal(err)
	}
}

// stream is one RTP packet of the far end with an SSRC, a payload type and a payload of size bytes.
func stream(t *testing.T, ssrc uint32, pt uint8, seq uint16, size int) []byte {
	t.Helper()
	b, err := (&packet.Packet{Version: 2, PayloadType: pt, SequenceNumber: seq, Timestamp: uint32(seq) * FrameSamples, SSRC: ssrc, Payload: make([]byte, size)}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func audioOf(t *testing.T, seqs ...uint16) (out [][]byte) {
	t.Helper()
	for _, seq := range seqs {
		out = append(out, pcmuPacket(t, seq))
	}
	return out
}

func senderReport(t *testing.T, ssrc uint32, ntp uint64) []byte {
	t.Helper()
	b, err := rtcp.BuildSR(rtcp.SR{SSRC: ssrc, NTPTime: ntp})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReportsGoWhereTheAnswerWantsThem(t *testing.T) {
	for name, tc := range map[string]struct {
		answer func(b *behavior, other int)
		want   func(r *rtcpRig) *inbox
	}{
		"rtcp-mux": {nil, func(r *rtcpRig) *inbox { return r.media }},
		"rtcp-mux wins over a port": {func(b *behavior, other int) {
			b.rtcp = fmt.Sprintf("a=rtcp:%d\r\na=rtcp-mux\r\n", other)
		}, func(r *rtcpRig) *inbox { return r.media }},
		"a port of its own": {func(b *behavior, other int) {
			b.rtcp = fmt.Sprintf("a=rtcp:%d\r\n", other)
		}, func(r *rtcpRig) *inbox { return r.other }},
		"a port and an address": {func(b *behavior, other int) {
			b.rtcp = fmt.Sprintf("a=rtcp:%d IN IP4 127.0.0.1\r\n", other)
		}, func(r *rtcpRig) *inbox { return r.other }},
		"neither":   {func(b *behavior, _ int) { b.noRTCP = true }, func(r *rtcpRig) *inbox { return r.next }},
		"malformed": {func(b *behavior, _ int) { b.rtcp = "a=rtcp:x\r\n" }, func(r *rtcpRig) *inbox { return r.next }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRTCPRig(t, 50*time.Millisecond, tc.answer)
			want := tc.want(r)
			eventually(t, "two reports", func() bool { return len(want.reports()) >= 2 })
			r.hangup()
			want.final(t)
			for _, c := range want.reports() {
				if c.from != r.to {
					t.Errorf("a report came from %v, want the audio socket %v", c.from, r.to)
				}
			}
			for where, in := range map[string]*inbox{"the audio port": r.media, "port+1": r.next, "the third port": r.other} {
				if n := len(in.reports()); in != want && n != 0 {
					t.Errorf("%d reports at %s, want none", n, where)
				}
			}
		})
	}
}

func TestTheAnswerSaysWhereRTCPGoes(t *testing.T) {
	const head = "v=0\r\nc=IN IP4 127.0.0.1\r\n"
	for name, tc := range map[string]struct{ sdp, want string }{
		"mux":                     {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp-mux\r\n", "127.0.0.1:4000"},
		"a port":                  {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000\r\n", "127.0.0.1:5000"},
		"a port and an address":   {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000 IN IP4 127.0.0.9\r\n", "127.0.0.9:5000"},
		"the c= of the audio":     {head + "m=audio 4000 RTP/AVP 0\r\nc=IN IP4 127.0.0.2\r\na=rtcp:5000\r\n", "127.0.0.2:5000"},
		"neither":                 {head + "m=audio 4000 RTP/AVP 0\r\n", "127.0.0.1:4001"},
		"no number":               {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:x\r\n", "127.0.0.1:4001"},
		"no port":                 {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:\r\n", "127.0.0.1:4001"},
		"port 0":                  {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:0\r\n", "127.0.0.1:4001"},
		"a port too large":        {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:65536\r\n", "127.0.0.1:4001"},
		"IPv6":                    {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000 IN IP6 ::1\r\n", "127.0.0.1:4001"},
		"IPv6 called IP4":         {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000 IN IP4 ::1\r\n", "127.0.0.1:4001"},
		"another network":         {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000 ATM IP4 127.0.0.1\r\n", "127.0.0.1:4001"},
		"half an address":         {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000 IN IP4\r\n", "127.0.0.1:4001"},
		"an unusable address":     {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000 IN IP4 0.0.0.0\r\n", "127.0.0.1:4001"},
		"a multicast address":     {head + "m=audio 4000 RTP/AVP 0\r\na=rtcp:5000 IN IP4 224.0.0.1\r\n", "127.0.0.1:4001"},
		"the last port":           {head + "m=audio 65535 RTP/AVP 0\r\n", "invalid AddrPort"},
		"the last port, mux":      {head + "m=audio 65535 RTP/AVP 0\r\na=rtcp-mux\r\n", "127.0.0.1:65535"},
		"lines of the session":    {head + "a=rtcp-mux\r\na=rtcp:5000\r\nm=audio 4000 RTP/AVP 0\r\n", "127.0.0.1:4001"},
		"lines of another stream": {head + "m=audio 4000 RTP/AVP 0\r\nm=video 6000 RTP/AVP 96\r\na=rtcp-mux\r\na=rtcp:5000\r\n", "127.0.0.1:4001"},
	} {
		answer, err := sdpPeer(tc.sdp)
		if err != nil || answer.rtcp.String() != tc.want {
			t.Errorf("%s: RTCP to %v, %v, want %s", name, answer.rtcp, err, tc.want)
		}
	}
}

func TestAReportIsACompoundOfTheStreamThatThePhoneSends(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	if err := r.call.SendDTMF(t.Context(), "1"); err != nil {
		t.Fatal(err)
	}
	r.hangup()
	last := r.media.final(t)
	if len(last.packets) != 3 {
		t.Fatalf("%d packets in the compound, want SR, SDES and BYE", len(last.packets))
	}
	sent := r.media.packets()
	first := sent[0]
	sr, isSR := last.packets[0].(rtcp.SR)
	if !isSR || sr.SSRC != first.SSRC || sr.PacketCount == 0 || sr.OctetCount == 0 || len(sr.Reports) != 0 {
		t.Fatalf("first packet %+v, want an SR of SSRC %d without a block: the far end sent nothing", last.packets[0], first.SSRC)
	}
	sdes, isSDES := last.packets[1].(rtcp.SDES)
	if !isSDES || len(sdes.Chunks) != 1 || sdes.Chunks[0].SSRC != first.SSRC || sdes.Chunks[0].CNAME == "" || strings.Contains(sdes.Chunks[0].CNAME, "alice") {
		t.Errorf("second packet %+v, want a random CNAME of SSRC %d", last.packets[1], first.SSRC)
	}
	if bye, _ := last.bye(); !slices.Equal(bye.Sources, []uint32{first.SSRC}) {
		t.Errorf("BYE of %v, want SSRC %d", bye.Sources, first.SSRC)
	}
	// Every packet counts, key presses included.
	keys := 0
	for _, p := range sent {
		if p.PayloadType == offeredEvents {
			keys++
		}
	}
	if keys == 0 {
		t.Fatal("no key packet arrived")
	}
	eventually(t, "as many packets as counted", func() bool { return uint32(len(r.media.packets())) == r.call.MediaStats().PacketsSent })
}

func TestTheReportTimeRunsOnDuringAKeyPress(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	go func() { _ = r.call.SendDTMF(t.Context(), "1") }()
	eventually(t, "the end of a held key", func() bool {
		sent := r.media.packets()
		last := sent[len(sent)-1]
		return last.PayloadType == offeredEvents && last.Payload[1]&0x80 != 0
	})
	r.call.End()
	last := r.media.final(t)
	sr, _ := last.packets[0].(rtcp.SR)
	first := r.media.packets()[0]
	// The packets of a press carry the time of its start; the report must have the clock of the stream.
	if clock := first.Timestamp + (sr.PacketCount-1)*FrameSamples; int32(sr.RTPTime-clock) < 0 {
		t.Errorf("RTP time of the SR is %d units behind the stream", clock-sr.RTPTime)
	}
}

func TestLostPacketsAreInTheStatsAndInTheReport(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 1, 3, 4, 5, 6, 8, 9, 10)...)
	r.received(8) // reads the stats again and again, which must not use up the interval of the report
	got := r.call.MediaStats()
	if got.PacketsLost != 2 || got.FractionLost != 0.2 || got.PacketsSent == 0 {
		t.Errorf("stats %+v, want 2 of 10 lost", got)
	}
	r.hangup()
	b, ok := r.media.final(t).block()
	if !ok || b.SSRC != 7 || b.CumulativeLost != 2 || b.FractionLost != 51 || b.HighestSeq != 10 {
		t.Errorf("report block %+v, want SSRC 7, 2 lost and the fraction 2*256/10 = 51", b)
	}
	if after := r.call.MediaStats(); after.PacketsReceived != 8 || after.PacketsLost != 2 {
		t.Errorf("stats after the end %+v", after)
	}
}

func TestAReportDuringTheCallShowsTheLoss(t *testing.T) {
	r := newRTCPRig(t, 50*time.Millisecond, nil)
	r.send(audioOf(t, 1, 3, 4, 5, 6, 8, 9, 10)...)
	eventually(t, "a report with 2 lost", func() bool {
		all := r.media.reports()
		if len(all) == 0 {
			return false
		}
		b, _ := all[len(all)-1].block()
		return b.CumulativeLost == 2
	})
	if !slices.ContainsFunc(r.media.reports(), func(c compound) bool { b, _ := c.block(); return b.FractionLost > 0 }) {
		t.Error("no report shows a fraction lost")
	}
}

func TestAStreamWithoutLossReportsNone(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9)...) // from 0: the first packet must not count as a wrap
	r.received(10)
	if got := r.call.MediaStats(); got.PacketsLost != 0 || got.FractionLost != 0 {
		t.Errorf("stats %+v, want no loss", got)
	}
	r.hangup()
	if b, ok := r.media.final(t).block(); !ok || b.CumulativeLost != 0 || b.FractionLost != 0 || b.HighestSeq != 9 {
		t.Errorf("report block %+v, want no loss up to 9", b)
	}
}

func TestKeyPressesAndOtherPayloadsAreNotLoss(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 1, 2)...)
	for seq := uint16(3); seq <= 6; seq++ {
		r.send(eventPacket(t, 101, seq, 480, 5, seq > 4, 160*(seq-2)))
	}
	r.send(stream(t, 7, 99, 7, 20), stream(t, 7, 0, 8, 0)) // a type that was not agreed, and no payload at all
	r.send(audioOf(t, 9, 10)...)
	r.received(10)
	if got := r.call.MediaStats(); got.PacketsLost != 0 || got.FractionLost != 0 {
		t.Errorf("stats %+v, want no loss", got)
	}
	r.hangup()
	if b, ok := r.media.final(t).block(); !ok || b.CumulativeLost != 0 || b.FractionLost != 0 {
		t.Errorf("report block %+v, want no loss", b)
	}
}

func TestDuplicatesMakeTheLossNegativeButNotTheFraction(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 1, 2, 2, 2)...)
	r.received(4)
	if got := r.call.MediaStats(); got.PacketsLost != -2 || got.FractionLost != 0 {
		t.Errorf("stats %+v, want -2 lost and the fraction 0", got)
	}
}

func TestANewSourceStartsTheFiguresAgain(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 1, 5)...)
	r.received(2)
	if got := r.call.MediaStats().PacketsLost; got != 3 {
		t.Fatalf("%d lost, want 3", got)
	}
	r.send(stream(t, 9, 0, 40000, 160), stream(t, 9, 0, 40001, 160), stream(t, 9, 0, 40002, 160))
	r.received(3)
	if got := r.call.MediaStats(); got.PacketsLost != 0 {
		t.Errorf("stats %+v, want those of the new SSRC", got)
	}
	r.hangup()
	if b, ok := r.media.final(t).block(); !ok || b.SSRC != 9 || b.CumulativeLost != 0 {
		t.Errorf("report block %+v, want SSRC 9 without loss", b)
	}
}

func TestMediaStatsGivesTheJitterAsATime(t *testing.T) {
	phone, _ := testPhone(t, newSIPPeer(t))
	c := newCall(phone, room)
	var err error
	if c.stats, err = newMediaStats(); err != nil {
		t.Fatal(err)
	}
	if got := c.MediaStats(); got != (MediaStats{Codec: "PCMU"}) { // newCall presets PCMU until the answer says otherwise
		t.Errorf("stats before any packet %+v", got)
	}
	at := time.Now()
	c.stats.Update(1, 7, 160, at)
	c.stats.Update(2, 7, 320, at.Add(40*time.Millisecond)) // 20 ms late: 160 units, 160/16 = 10 units of 125 us
	if got := c.MediaStats().Jitter; got != 1250*time.Microsecond {
		t.Errorf("jitter %v, want 1.25ms", got)
	}
}

func TestTheEndOfACallSendsOneByeAndNoRTCPAfterIt(t *testing.T) {
	for name, tc := range map[string]struct {
		interval time.Duration
		end      func(r *rtcpRig)
	}{
		"hung up here after reports":           {20 * time.Millisecond, (*rtcpRig).hangup},
		"hung up here before the interval":     {never, (*rtcpRig).hangup},
		"hung up there before the interval":    {never, func(r *rtcpRig) { farEndHangsUp(r.T, r.p, r.call) }},
		"hung up there after reports went out": {20 * time.Millisecond, func(r *rtcpRig) { farEndHangsUp(r.T, r.p, r.call) }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRTCPRig(t, tc.interval, nil)
			if tc.interval != never {
				eventually(t, "two reports", func() bool { return len(r.media.reports()) >= 2 })
			}
			tc.end(r)
			r.media.final(t)
			time.Sleep(100 * time.Millisecond) // five intervals
			all := r.media.reports()
			for i, c := range all {
				if _, isBye := c.bye(); isBye != (i == len(all)-1) {
					t.Errorf("compound %d of %d: BYE %v; want one BYE and no RTCP after it", i+1, len(all), isBye)
				}
			}
			if tc.interval == never && len(all) != 1 {
				t.Errorf("%d compounds before the first interval, want only the last one", len(all))
			}
		})
	}
}

func TestTheSIPByeWaitsForTheLastReport(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	gate := make(chan struct{})
	r.call.reported = gate // teardown reads it only after the end of the call
	r.call.End()
	time.Sleep(100 * time.Millisecond)
	if n := len(r.p.received("BYE")); n != 0 {
		t.Errorf("%d SIP BYE before the last report was sent", n)
	}
	close(gate)
	r.p.await("BYE", 1)
}

func TestACallWithoutAnRTCPAddressSendsNoneAndStillEnds(t *testing.T) {
	r := newRTCPRig(t, 20*time.Millisecond, nil)
	r.hangup()
	seen := len(r.media.reports())
	r.p.behave(behavior{inviteStatus: "200 OK", noRTCP: true, port: 65535})
	call := dial(t, r.phone)
	time.Sleep(60 * time.Millisecond)
	if err := call.Hangup(t.Context()); err != nil {
		t.Errorf("hang-up: %v", err)
	}
	if got := call.MediaStats(); got.PacketsSent == 0 {
		t.Errorf("stats %+v, want those of the sent audio", got)
	}
	if n := len(r.media.reports()) + len(r.next.reports()); n != seen {
		t.Errorf("%d reports of a call that has no address for them", n-seen)
	}
}

func TestACallWithReportsLeavesNoGoroutine(t *testing.T) {
	for _, interval := range []time.Duration{20 * time.Millisecond, never} {
		media, _ := adjacent(t)
		in := collect(media)
		p := newSIPPeerOn(t, media)
		phone, _ := testPhone(t, p)
		phone.reportInterval = interval
		before := runtime.NumGoroutine()
		call := dial(t, phone)
		time.Sleep(50 * time.Millisecond)
		if err := call.Hangup(t.Context()); err != nil {
			t.Fatal(err)
		}
		in.final(t)
		if err := phone.Close(); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the goroutines of the call have ended", func() bool { return runtime.NumGoroutine() <= before })
	}
}

func TestRTCPDoesNotKeepTheCallAlive(t *testing.T) {
	r := watched(t)
	r.repeatUntilBye(40, func() { r.write(senderReport(t, 7, 1)) })
	r.byeFollows()
}

func TestRTCPIsNeitherCountedNorHeardAsAudio(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	rr, err := rtcp.BuildRR(rtcp.RR{SSRC: 7})
	if err != nil {
		t.Fatal(err)
	}
	bye, err := rtcp.BuildBYE(rtcp.BYE{Sources: []uint32{7}})
	if err != nil {
		t.Fatal(err)
	}
	r.send(audioOf(t, 1, 2)...)
	r.send(senderReport(t, 7, 1), rr, bye, append(senderReport(t, 7, 2), bye...))
	r.send(audioOf(t, 3, 4)...)
	r.received(4)
	if got := r.call.MediaStats(); got.PacketsLost != 0 {
		t.Errorf("stats %+v, want no loss", got)
	}
	eventually(t, "four frames", func() bool { return len(r.rec.heard.all()) >= 4 })
	time.Sleep(60 * time.Millisecond)
	if n := len(r.rec.heard.all()); n != 4 {
		t.Errorf("%d frames heard, want the 4 of the audio", n)
	}
	r.hangup() // the RTCP BYE of the far end has not ended the call
}

func TestOnlySenderReportsOfTheStreamCount(t *testing.T) {
	r := newRTCPRig(t, never, func(b *behavior, other int) { b.rtcp = fmt.Sprintf("a=rtcp:%d\r\n", other) })
	r.send(senderReport(t, 7, 1<<16)) // before the stream has begun
	r.send(audioOf(t, 1)...)
	r.received(1)
	r.sendFrom(r.other, senderReport(t, 7, 2<<16)) // from the address of a=rtcp
	r.send(senderReport(t, 99, 3<<16))             // of another source
	r.sendFrom(r.next, senderReport(t, 7, 4<<16))  // from a foreign address
	r.sendFrom(r.other, audioOf(t, 3)...)          // audio comes only from the audio address
	r.send(audioOf(t, 2)...)
	r.received(2)
	r.hangup()
	b, ok := r.other.final(t).block()
	if !ok || b.LastSR != 2 || b.HighestSeq != 2 || b.CumulativeLost != 0 {
		t.Errorf("report block %+v, want the SR 2 of the stream and the packets 1 and 2", b)
	}
}

func TestASenderReportInMuxCounts(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 1)...)
	r.send(senderReport(t, 7, 5<<16))
	r.send(audioOf(t, 2)...)
	r.received(2)
	r.hangup()
	if b, _ := r.media.final(t).block(); b.LastSR != 5 {
		t.Errorf("report block %+v, want the SR 5", b)
	}
}

func TestMalformedRTCPIsDropped(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 1)...)
	whole := senderReport(t, 7, 1<<16)
	for n := range whole {
		r.send(whole[:n])
	}
	r.send([]byte{0x80, 192, 0xff, 0xff}, []byte{0x9f, 201, 0, 0}, []byte{0xa0, 203, 0, 0}, []byte{0x81, 202, 0, 1, 0, 0, 0, 7}, []byte{0, 223})
	r.send(audioOf(t, 2)...)
	r.received(2)
	r.hangup()
	if b, _ := r.media.final(t).block(); b.LastSR != 0 || b.CumulativeLost != 0 {
		t.Errorf("report block %+v, want no SR and no loss", b)
	}
}

func TestRTCPIsToldFromRTPByItsSecondByte(t *testing.T) {
	for second, want := range map[byte]bool{0: false, 0x80: false, 0x80 | 101: false, 191: false, 192: true, 200: true, 223: true, 224: false} {
		if got := isRTCP([]byte{0x80, second}); got != want {
			t.Errorf("second byte %d: %v, want %v", second, got, want)
		}
	}
	if isRTCP(nil) || isRTCP([]byte{0x80}) {
		t.Error("a datagram without a second byte is not RTCP")
	}
}

func TestAPhoneReportsEveryFiveSecondsByDefault(t *testing.T) {
	phone, err := New(Config{Bind: netip.MustParseAddrPort("127.0.0.1:0"), Proxy: netip.MustParseAddrPort("127.0.0.1:5060"), Identity: "sip:alice@ims.example"})
	if err != nil {
		t.Fatal(err)
	}
	if phone.reportInterval != 5*time.Second {
		t.Errorf("interval %v, want 5s", phone.reportInterval)
	}
}

func TestBeforeAnythingWasSentTheReportIsAReceiverReport(t *testing.T) {
	phone, _ := testPhone(t, newSIPPeer(t))
	c := newCall(phone, room)
	var err error
	if c.stats, err = newMediaStats(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	c.stats.Update(1, 7, 160, now)
	data, err := c.report(now, false)
	if err != nil {
		t.Fatal(err)
	}
	packets, err := rtcp.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if rr, ok := packets[0].(rtcp.RR); !ok || len(packets) != 2 || rr.SSRC != c.ssrc || len(rr.Reports) != 1 || rr.Reports[0].SSRC != 7 {
		t.Errorf("report %+v, want an RR about SSRC 7 and the CNAME", packets)
	}
	c.cname = "" // cannot be written
	if data, err := c.report(now, true); err == nil {
		t.Errorf("report %x without a CNAME", data)
	}
}

// answerLines returns the lines `phone: answer media` of a JSON log.
func answerLines(t *testing.T, logs *logBuffer) (lines []map[string]any) {
	t.Helper()
	for text := range strings.Lines(logs.String()) {
		var line map[string]any
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatal(err)
		}
		if line["msg"] == "phone: answer media" {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestMediaStatsAndTheLogNameTheCodecAndTheMux(t *testing.T) {
	for name, tc := range map[string]struct {
		answer func(b *behavior, other int)
		codec  string
		mux    bool
	}{
		"PCMA without mux": {func(b *behavior, _ int) { b.audio, b.noRTCP = "8", true }, "PCMA", false},
		"PCMU with mux":    {nil, "PCMU", true},
		"PCMA with mux":    {func(b *behavior, _ int) { b.audio = "8" }, "PCMA", true},
		"PCMU without mux": {func(b *behavior, _ int) { b.noRTCP = true }, "PCMU", false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRTCPRig(t, never, tc.answer)
			if got := r.call.MediaStats(); got.Codec != tc.codec || got.RTCPMux != tc.mux {
				t.Errorf("stats %+v, want codec %s and mux %v", got, tc.codec, tc.mux)
			}
			r.hangup()
			if got := r.call.MediaStats(); got.Codec != tc.codec || got.RTCPMux != tc.mux {
				t.Errorf("stats after Done %+v, want codec %s and mux %v", got, tc.codec, tc.mux)
			}
			lines := answerLines(t, r.logs)
			if len(lines) != 1 {
				t.Fatalf("%d lines about the answer, want 1:\n%s", len(lines), r.logs)
			}
			delete(lines[0], "time")
			want := map[string]any{
				"level": "INFO", "msg": "phone: answer media", "call_id": r.call.ID(), "codec": tc.codec, "rtcp_mux": tc.mux,
				"audio": r.media.conn.LocalAddr().String(),
			}
			if !maps.Equal(lines[0], want) {
				t.Errorf("line %v, want %v", lines[0], want)
			}
		})
	}
}

func TestRTCPReceivedCountsPacketsNotDatagrams(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	if got := r.call.MediaStats().RTCPReceived; got != 0 {
		t.Fatalf("%d RTCP packets before any arrived", got)
	}
	rr, err := rtcp.BuildRR(rtcp.RR{SSRC: 7})
	if err != nil {
		t.Fatal(err)
	}
	sdes, err := rtcp.BuildSDES(7, "far")
	if err != nil {
		t.Fatal(err)
	}
	waitRTCP := func(n uint32) {
		t.Helper()
		eventually(t, fmt.Sprintf("%d RTCP packets counted", n), func() bool { return r.call.MediaStats().RTCPReceived == n })
	}
	r.send(senderReport(t, 7, 1<<16), senderReport(t, 99, 2<<16), rr) // the SR of its stream and two others
	waitRTCP(3)
	r.send(slices.Concat(senderReport(t, 7, 3<<16), sdes)) // one compound datagram of two packets
	waitRTCP(5)
	r.hangup()
	if got := r.call.MediaStats().RTCPReceived; got != 5 {
		t.Errorf("%d RTCP packets after Done, want 5", got)
	}
}

func TestRTCPReceivedLeavesOutWhatIsNotRTCPFromAnAcceptedAddress(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	whole := senderReport(t, 7, 1<<16)
	for n := range whole {
		r.send(whole[:n]) // the heads of a packet
	}
	r.send(slices.Concat(whole, []byte{0x9f, 201, 0, 0})) // a good packet, then a bad one: the datagram is dropped whole
	r.send(audioOf(t, 1, 2)...)                           // RTP
	r.sendFrom(r.next, senderReport(t, 7, 2<<16))         // from a foreign address
	r.send(senderReport(t, 7, 3<<16))                     // the one that counts, after all the others
	eventually(t, "the marker", func() bool { return r.call.MediaStats().RTCPReceived >= 1 })
	r.received(2)
	if got := r.call.MediaStats().RTCPReceived; got != 1 {
		t.Errorf("%d RTCP packets counted, want only the last one", got)
	}
	r.hangup()
}

func TestRTCPReceivedIsZeroWhenOnlyRTPCame(t *testing.T) {
	r := newRTCPRig(t, never, nil)
	r.send(audioOf(t, 1, 2, 3)...)
	r.received(3)
	r.hangup()
	if got := r.call.MediaStats().RTCPReceived; got != 0 {
		t.Errorf("%d RTCP packets counted, want 0", got)
	}
}
