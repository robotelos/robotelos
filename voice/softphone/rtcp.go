// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/robotelos/robotelos/voice/rtp/rtcp"
)

// MediaStats are the figures of the RTP of a call as measured at the socket, before the jitter buffer: a packet that arrives too
// late to be played is received, not lost. The receive figures are those of the current SSRC of the far end. They start again with
// a new SSRC, and with a jump of the sequence number of 3000 or more (or 100 or more back) that the next packet confirms (RFC 3550
// A.1). Packets of any payload type count. Codec, RTCPMux and RTCPReceived are facts of the whole call and are never reset.
type MediaStats struct {
	PacketsReceived uint32        // key presses and duplicates included
	PacketsLost     int32         // negative when duplicates exceed the loss
	FractionLost    float64       // 0..1, over the whole stream; 0 when PacketsLost is negative
	Jitter          time.Duration // RFC 3550 A.8. The packets of a held key share one timestamp (RFC 4733) and so raise it
	PacketsSent     uint32        // key presses included
	Codec           string        // "PCMU" or "PCMA": the audio format of the answer; "PCMU" until the answer was read
	RTCPMux         bool          // the audio section of the answer carried a=rtcp-mux; without it RTCP sent to the port above is not heard
	// RTCPReceived counts RTCP packets (not datagrams) that parsed, from the audio address and the RTCP address of the far end, over
	// the whole call and for any SSRC. A datagram with a malformed part is dropped whole and counts none. RTP does not count.
	RTCPReceived uint32
}

// MediaStats returns the figures so far. It may be called at any time, also after Done, and does not change what the RTCP reports
// say.
func (c *Call) MediaStats() MediaStats {
	s := c.stats.Snapshot()
	c.mu.Lock()
	name, mux := c.codec.name, c.mux
	c.mu.Unlock()
	out := MediaStats{
		PacketsReceived: s.Received, PacketsLost: s.Lost, PacketsSent: s.PacketsSent,
		Jitter: time.Duration(s.Jitter) * time.Second / SampleRate,
		Codec:  name, RTCPMux: mux, RTCPReceived: c.rtcpReceived.Load(),
	}
	if s.Lost > 0 {
		out.FractionLost = float64(s.Lost) / float64(s.Expected)
	}
	return out
}

func newMediaStats() (*rtcp.Stats, error) {
	// The address of the far end was negotiated, so its first packet counts.
	s, err := rtcp.NewStats(rtcp.StatsConfig{ClockRate: SampleRate, SkipProbation: true})
	if err != nil {
		return nil, fmt.Errorf("softphone: the media statistics: %w", err)
	}
	return s, nil
}

// isRTCP tells RTCP from RTP on one socket by the second byte (RFC 5761, 4).
func isRTCP(datagram []byte) bool {
	return len(datagram) > 1 && datagram[1] >= 192 && datagram[1] <= 223
}

// heardRTCP reads RTCP of the far end: it counts the packets of a datagram that parses (RTCPReceived), and of a sender report of its
// stream it keeps the time, for the next report. The rest of the content is
// dropped, and a malformed datagram is dropped whole and not counted. RTCP is no sign of life for the media watchdog.
func (c *Call) heardRTCP(datagram []byte, arrival time.Time) {
	packets, err := rtcp.Parse(datagram)
	if err != nil {
		c.cfg.Log.Debug("phone: dropped RTCP", "call_id", c.id, "error", err)
		return
	}
	c.rtcpReceived.Add(uint32(len(packets))) //nolint:gosec // a datagram holds far fewer than 2^32 packets
	for _, p := range packets {
		sr, ok := p.(rtcp.SR)
		if !ok {
			continue
		}
		// receiveAudio is the only one that moves the statistics to another source, and it calls this: the source stays the same here.
		if s := c.stats.Snapshot(); s.Valid && s.SSRC == sr.SSRC {
			c.stats.ReceivedSR(sr.NTPTime, arrival)
		}
	}
}

// sendReports sends a report to the RTCP address of the far end every reportInterval, and one with a BYE when the call has ended.
// It is the only writer of RTCP, so nothing follows the BYE. It closes sent after the last one; teardown waits for that.
func (c *Call) sendReports(to netip.AddrPort, sent chan<- struct{}) {
	defer close(sent)
	ticker := time.NewTicker(c.phone.reportInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.over:
			c.sendReport(to, true)
			return
		case <-ticker.C:
			c.sendReport(to, false)
		}
	}
}

func (c *Call) sendReport(to netip.AddrPort, last bool) {
	data, err := c.report(time.Now(), last)
	if err == nil {
		_, err = c.media.WriteToUDPAddrPort(data, to)
	}
	if err != nil {
		c.cfg.Log.Debug("phone: dropped a report", "call_id", c.id, "error", err)
	}
}

// report builds a compound packet (RFC 3550, 6.1): a sender report, or a receiver report as long as nothing was sent, the CNAME,
// and a BYE in the last one.
func (c *Call) report(now time.Time, last bool) ([]byte, error) {
	var blocks []rtcp.ReportBlock
	if b, ok := c.stats.Report(now); ok {
		blocks = append(blocks, b)
	}
	var head, name, bye []byte
	var headErr, nameErr, byeErr error
	if s := c.stats.SenderInfo(now); s.PacketCount > 0 {
		head, headErr = rtcp.BuildSR(rtcp.SR{
			SSRC: c.ssrc, NTPTime: s.NTPTime, RTPTime: s.RTPTime, PacketCount: s.PacketCount, OctetCount: s.OctetCount, Reports: blocks,
		})
	} else {
		head, headErr = rtcp.BuildRR(rtcp.RR{SSRC: c.ssrc, Reports: blocks})
	}
	name, nameErr = rtcp.BuildSDES(c.ssrc, c.cname)
	if last {
		bye, byeErr = rtcp.BuildBYE(rtcp.BYE{Sources: []uint32{c.ssrc}})
	}
	if err := errors.Join(headErr, nameErr, byeErr); err != nil {
		return nil, fmt.Errorf("softphone: build a report: %w", err)
	}
	return slices.Concat(head, name, bye), nil
}
