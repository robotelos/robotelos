// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build xphone_spike

package xphonespike

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice/rtp"
)

// legCheck checks the decoded audio of the streams that match one address, independently of xphone.
func legCheck(streams []*Stream, match func(*Stream) bool, present int, absent []int) error {
	var tried []string
	for _, s := range streams {
		if !match(s) {
			continue
		}
		err := CheckMarker(s.Frames, present, absent)
		if err == nil {
			return nil
		}
		tried = append(tried, fmt.Sprintf("%v->%v ssrc %08x: %v", s.Source, s.Destination, s.SSRC, err))
		if errors.Is(err, ErrWrongMarker) {
			return fmt.Errorf("%w (%s)", ErrWrongMarker, strings.Join(tried, "; "))
		}
	}
	if len(tried) == 0 {
		return fmt.Errorf("%w: no RTP stream at that address", ErrMarkerMissing)
	}
	return fmt.Errorf("%w (%s)", ErrMarkerMissing, strings.Join(tried, "; "))
}

// TestCaptureEvidence decodes the markers and DTMF from the capture of the lab run, without xphone.
func TestCaptureEvidence(t *testing.T) {
	out := os.Getenv("XPHONE_SPIKE_OUT")
	pcap := os.Getenv("XPHONE_SPIKE_PCAP")
	if out == "" || pcap == "" {
		t.Skip("XPHONE_SPIKE_OUT and XPHONE_SPIKE_PCAP name the run")
	}
	data, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	datagrams, err := ReadPcap(pcap)
	if err != nil {
		t.Fatal(err)
	}
	streams := RTPStreams(datagrams)
	local := netip.MustParseAddr(m.LocalIP)
	t.Logf("%d datagrams, %d RTP streams, %d calls in the manifest", len(datagrams), len(streams), len(m.Calls))
	var all []int
	for _, c := range m.Calls {
		all = append(all, c.CallerHz, c.CalleeHz)
	}
	others := func(keep ...int) []int {
		var rest []int
		for _, hz := range all {
			if hz != keep[0] && hz != keep[1] {
				rest = append(rest, hz)
			}
		}
		return rest
	}
	from := func(port int) func(*Stream) bool {
		return func(s *Stream) bool { return s.Source == netip.AddrPortFrom(local, uint16(port)) }
	}
	to := func(port int) func(*Stream) bool {
		return func(s *Stream) bool { return s.Destination == netip.AddrPortFrom(local, uint16(port)) }
	}
	if len(m.Calls) == 0 {
		t.Fatal("the manifest names no call")
	}
	for _, c := range m.Calls {
		t.Run(c.Name, func(t *testing.T) {
			absentForCallee := append([]int{c.CalleeHz}, others(c.CallerHz, c.CalleeHz)...)
			absentForCaller := append([]int{c.CallerHz}, others(c.CallerHz, c.CalleeHz)...)
			if err := legCheck(streams, from(c.CallerRTP), c.CallerHz, nil); err != nil {
				t.Errorf("caller sends %d Hz: %v", c.CallerHz, err)
			}
			if err := legCheck(streams, to(c.CalleeRTP), c.CallerHz, absentForCallee); err != nil {
				t.Errorf("callee receives %d Hz from Asterisk: %v", c.CallerHz, err)
			}
			calleeSends := legCheck(streams, from(c.CalleeRTP), c.CalleeHz, nil)
			callerHears := legCheck(streams, to(c.CallerRTP), c.CalleeHz, absentForCaller)
			if c.Silent {
				// Negative control on the wire: a marker that nobody sent must fail the check.
				if !errors.Is(callerHears, ErrMarkerMissing) {
					t.Errorf("negative control: the caller of a silent callee 'heard' %d Hz: %v", c.CalleeHz, callerHears)
				} else {
					t.Logf("negative control (expected failure): %v", callerHears)
				}
				return
			}
			if calleeSends != nil {
				t.Errorf("callee sends %d Hz: %v", c.CalleeHz, calleeSends)
			}
			if callerHears != nil {
				t.Errorf("caller receives %d Hz from Asterisk: %v", c.CalleeHz, callerHears)
			}
			// Negative control on the wire: the callee's leg checked for the wrong marker must fail.
			if err := legCheck(streams, to(c.CalleeRTP), c.CalleeHz, []int{c.CallerHz}); !errors.Is(err, ErrWrongMarker) {
				t.Errorf("negative control: wrong marker on the callee's leg gave %v, want ErrWrongMarker", err)
			}
			for _, d := range []struct {
				digit string
				port  int
			}{{c.ToCallee, c.CalleeRTP}, {c.ToCaller, c.CallerRTP}} {
				if d.digit == "" {
					continue
				}
				var got []string
				for _, s := range streams {
					if to(d.port)(s) {
						for _, e := range s.Events {
							got = append(got, DTMFDigit(e))
						}
					}
				}
				if strings.Join(got, "") != d.digit {
					t.Errorf("RFC 4733 events to port %d: %v, want %q", d.port, got, d.digit)
				}
			}
		})
	}
	t.Run("sip_on_the_wire", func(t *testing.T) {
		// Counts SIP start lines in both directions; the full messages are in the Asterisk SIP logger.
		counts := map[string]int{}
		for _, d := range datagrams {
			line, _, _ := strings.Cut(string(d.Payload), "\r\n")
			if !strings.Contains(line, "SIP/2.0") {
				continue
			}
			dir := "out"
			if d.Destination.Addr() == local {
				dir = "in"
			}
			if d.Source.Addr() == local && d.Destination.Addr() == local {
				dir = "direct"
			}
			word := strings.Fields(line)[0]
			if word == "SIP/2.0" {
				word = strings.Join(strings.Fields(line)[:2], " ")
			}
			counts[dir+" "+word]++
		}
		t.Logf("SIP start lines: %v", counts)
		for _, want := range []string{"out REGISTER", "out INVITE", "in INVITE", "out BYE", "in BYE", "out CANCEL", "in CANCEL", "in SIP/2.0 486", "out SIP/2.0 486", "out ACK", "in ACK"} {
			if counts[want] == 0 {
				t.Errorf("no %q in the capture", want)
			}
		}
	})
}

// TestDetector checks the independent detector on synthetic audio and a synthetic capture, with its negative controls.
func TestDetector(t *testing.T) {
	frames := func(hz, n int) [][]int16 {
		var f [][]int16
		for range n {
			f = append(f, Tone(hz))
		}
		return f
	}
	if err := CheckMarker(frames(600, 20), 600, []int{1400}); err != nil {
		t.Errorf("clean marker: %v", err)
	}
	if err := CheckMarker(frames(600, 20), 1400, nil); !errors.Is(err, ErrMarkerMissing) {
		t.Errorf("wrong expected marker gave %v", err)
	}
	if err := CheckMarker(frames(600, 20), 1400, []int{600}); !errors.Is(err, ErrWrongMarker) {
		t.Errorf("present but forbidden marker gave %v", err)
	}
	if err := CheckMarker(frames(600, 5), 600, nil); !errors.Is(err, ErrMarkerMissing) {
		t.Errorf("too short a marker gave %v", err)
	}
	if err := CheckMarker(nil, 600, nil); !errors.Is(err, ErrMarkerMissing) {
		t.Errorf("no audio gave %v", err)
	}
	// A synthetic capture: Ethernet, IPv4, UDP, RTP PCMU of 1400 Hz.
	path := filepath.Join(t.TempDir(), "synthetic.pcap")
	file := []byte{0xd4, 0xc3, 0xb2, 0xa1, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 1, 0, 0, 0}
	for seq := range 20 {
		rtpPacket := make([]byte, 12+frameLength)
		rtpPacket[0] = 0x80
		binary.BigEndian.PutUint16(rtpPacket[2:], uint16(seq))
		binary.BigEndian.PutUint32(rtpPacket[8:], 0x1234)
		for i, s := range Tone(1400) {
			rtpPacket[12+i] = rtp.EncodePCMU(s)
		}
		udp := make([]byte, 8, 8+len(rtpPacket))
		binary.BigEndian.PutUint16(udp[0:], 4000)
		binary.BigEndian.PutUint16(udp[2:], 5000)
		binary.BigEndian.PutUint16(udp[4:], uint16(8+len(rtpPacket)))
		udp = append(udp, rtpPacket...)
		ip := []byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, 17, 0, 0, 10, 0, 0, 1, 10, 0, 0, 2}
		binary.BigEndian.PutUint16(ip[2:], uint16(20+len(udp)))
		frame := append(append(make([]byte, 12), 0x08, 0x00), append(ip, udp...)...)
		record := make([]byte, 16)
		binary.LittleEndian.PutUint32(record[8:], uint32(len(frame)))
		binary.LittleEndian.PutUint32(record[12:], uint32(len(frame)))
		file = append(append(file, record...), frame...)
	}
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	datagrams, err := ReadPcap(path)
	if err != nil {
		t.Fatal(err)
	}
	streams := RTPStreams(datagrams)
	if len(streams) != 1 || len(streams[0].Frames) != 20 {
		t.Fatalf("synthetic capture: %d streams", len(streams))
	}
	if err := CheckMarker(streams[0].Frames, 1400, []int{600}); err != nil {
		t.Errorf("synthetic capture: %v", err)
	}
	if err := CheckMarker(streams[0].Frames, 600, nil); !errors.Is(err, ErrMarkerMissing) {
		t.Errorf("synthetic capture, wrong marker: %v", err)
	}
}
