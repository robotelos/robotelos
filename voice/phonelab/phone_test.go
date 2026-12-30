// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

// farEnd is the proxy and the far end in one, seen only from outside the phone: it answers an INVITE with refuse or 200 OK, every
// BYE with 200 OK, and has the audio on a second socket. The SIP and RTP details of the phone are tested in voice/softphone; this
// fake checks only what the lab adds on top.
type farEnd struct {
	t          *testing.T
	sip, media *net.UDPConn
	refuse     string                        // a final answer instead of 200 OK, for example "486 Busy Here"
	codec      string                        // the codec the answer names: "PCMA" for payload type 8; empty: PCMU
	mux        bool                          // the answer carries a=rtcp-mux
	hold       chan struct{}                 // when set, an INVITE is answered only once it is closed
	holdBye    atomic.Pointer[chan struct{}] // when set, a BYE is answered only once it is closed

	mu       sync.Mutex
	phone    netip.AddrPort // where the SIP of the phone comes from
	callID   string
	requests []string // the methods the phone sent, and "SIP/2.0" for its answers
}

func newFarEnd(t *testing.T, refuse string) *farEnd {
	t.Helper()
	f := newIdleFarEnd(t, refuse)
	f.start()
	return f
}

// newIdleFarEnd opens the sockets but does not answer yet: a test sets codec and mux, then calls start.
func newIdleFarEnd(t *testing.T, refuse string) *farEnd {
	t.Helper()
	return &farEnd{t: t, sip: loopback(t), media: loopback(t), refuse: refuse}
}

func (f *farEnd) start() { go f.serve() }

func loopback(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (f *farEnd) serve() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := f.sip.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			continue // Windows reports an unreachable port as a read error
		}
		head, _, _ := strings.Cut(string(buf[:n]), "\r\n\r\n")
		lines := strings.Split(head, "\r\n")
		header := func(name string) string {
			for _, line := range lines[1:] {
				if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), name) {
					return strings.TrimSpace(v)
				}
			}
			return ""
		}
		method, _, _ := strings.Cut(lines[0], " ")
		f.mu.Lock()
		f.phone, f.requests = from, append(f.requests, method)
		if method == "INVITE" {
			f.callID = header("Call-ID")
		}
		f.mu.Unlock()
		var reply strings.Builder
		status, body := "200 OK", ""
		switch method {
		case "INVITE":
			if f.hold != nil {
				<-f.hold
			}
			if f.refuse != "" {
				status = f.refuse
			} else {
				format, name := "0", "PCMU"
				if f.codec == "PCMA" {
					format, name = "8", "PCMA"
				}
				body = fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=far\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP %s 101\r\n"+
					"a=rtpmap:%s %s/8000\r\na=rtpmap:101 telephone-event/8000\r\n", f.media.LocalAddr().(*net.UDPAddr).Port, format, format, name)
				if f.mux {
					body += "a=rtcp-mux\r\n"
				}
			}
		case "BYE":
			if ch := f.holdBye.Load(); ch != nil {
				<-*ch
			}
		default:
			continue
		}
		fmt.Fprintf(&reply, "SIP/2.0 %s\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=far\r\nCall-ID: %s\r\nCSeq: %s\r\n", status,
			header("Via"), header("From"), header("To"), header("Call-ID"), header("CSeq"))
		if body != "" {
			fmt.Fprintf(&reply, "Contact: <sip:far@%s>\r\nContent-Type: application/sdp\r\n", f.sip.LocalAddr())
		}
		fmt.Fprintf(&reply, "Content-Length: %d\r\n\r\n%s", len(body), body)
		_, _ = f.sip.WriteToUDPAddrPort([]byte(reply.String()), from)
	}
}

func (f *farEnd) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, m := range f.requests {
		if m == method {
			n++
		}
	}
	return n
}

// inviteCallID is the Call-ID of the last INVITE.
func (f *farEnd) inviteCallID() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.callID
}

// hangUp sends the BYE of the far end and waits for the answer of the phone.
func (f *farEnd) hangUp() {
	f.t.Helper()
	f.mu.Lock()
	to, callID := f.phone, f.callID
	f.mu.Unlock()
	bye := fmt.Sprintf("BYE sip:lab@%s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bKfar\r\nFrom: <sip:room@x>;tag=far\r\nTo: <sip:alice@x>;tag=me\r\n"+
		"Call-ID: %s\r\nCSeq: 9 BYE\r\nContent-Length: 0\r\n\r\n", to, f.sip.LocalAddr(), callID)
	if _, err := f.sip.WriteToUDPAddrPort([]byte(bye), to); err != nil {
		f.t.Fatal(err)
	}
	eventually(f.t, "the answer to the BYE", func() bool { return f.count("SIP/2.0") >= 1 })
}

// next reads the next audio packet of the phone and returns its middle sample and where it came from.
func (f *farEnd) next() (sample int16, from netip.AddrPort) {
	f.t.Helper()
	_ = f.media.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 2048)
	n, from, err := f.media.ReadFromUDPAddrPort(buf)
	if err != nil {
		f.t.Fatal(err)
	}
	var pkt packet.Packet
	if err := pkt.Unmarshal(buf[:n]); err != nil {
		f.t.Fatal(err)
	}
	if len(pkt.Payload) > 80 {
		sample = rtp.DecodePCMU(pkt.Payload[80])
	}
	return sample, from
}

// sendAudio sends packets to the phone: a frame of 4000 and the key 7.
func (f *farEnd) sendAudio(to netip.AddrPort) {
	f.t.Helper()
	payload := make([]byte, 160)
	for i := range payload {
		payload[i] = rtp.EncodePCMU(4000)
	}
	for _, pkt := range []*packet.Packet{
		{Version: 2, PayloadType: 0, SequenceNumber: 1, Timestamp: 160, SSRC: 7, Payload: payload},
		{Version: 2, PayloadType: 101, SequenceNumber: 2, Timestamp: 320, SSRC: 7, Payload: []byte{7, 0x8a, 1, 0xe0}},
	} {
		data, err := pkt.Marshal()
		if err != nil {
			f.t.Fatal(err)
		}
		if _, err := f.media.WriteToUDPAddrPort(data, to); err != nil {
			f.t.Fatal(err)
		}
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never happened: %s", what)
}

// events counts what the phone handed to its PhoneConfig.
type events struct {
	mu                sync.Mutex
	sent, heard       int
	pressed           []string
	firstHeardSamples int
}

func (e *events) config(f *farEnd) PhoneConfig {
	return PhoneConfig{
		Proxy: f.sip.LocalAddr().(*net.UDPAddr).AddrPort(), Room: "sip:room@ims.example",
		Line: Line{Identity: "sip:alice@ims.example", Address: netip.MustParseAddrPort("127.0.0.1:0"), Route: "<sip:orig@172.22.0.20:6060;lr>"},
		Log:  slog.New(slog.DiscardHandler),
		Sent: func(time.Time, []int16) { e.mu.Lock(); e.sent++; e.mu.Unlock() },
		Heard: func(_ time.Time, pcm []int16) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.heard++
			if e.heard == 1 {
				e.firstHeardSamples = len(pcm)
			}
		},
		Pressed: func(_ time.Time, digit string) { e.mu.Lock(); e.pressed = append(e.pressed, digit); e.mu.Unlock() },
	}
}

func (e *events) counts() (sent, heard int, pressed []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sent, e.heard, slices.Clone(e.pressed)
}

func TestAPhoneSpeaksAtEightKilohertzHearsAndHangsUp(t *testing.T) {
	f := newFarEnd(t, "")
	var ev events
	phone := NewPhone(ev.config(f))
	t.Cleanup(func() { _ = phone.Hangup(context.Background()) })
	if err := phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	if phone.CallID() == "" {
		t.Error("no Call-ID after the dial")
	}
	speech := make([]int16, 24000/2) // 500 ms at 24 kHz
	for i := range speech {
		speech[i] = 8000 + int16(i%3)*300 // averages to 8300
	}
	began := time.Now()
	if err := phone.Speak(t.Context(), speech); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took < 450*time.Millisecond || took > 1500*time.Millisecond {
		t.Errorf("500 ms of speech took %v", took)
	}
	loud, media := 0, netip.AddrPort{}
	for v, from := f.next(); ; v, from = f.next() {
		media = from
		if v > 7900 && v < 8700 {
			loud++
		} else if loud > 0 {
			break
		}
	}
	if loud != 25 {
		t.Errorf("%d loud frames, want 25: 24 kHz becomes 8 kHz", loud)
	}
	f.sendAudio(media)
	eventually(t, "the far end heard", func() bool { _, heard, pressed := ev.counts(); return heard == 1 && len(pressed) == 1 })
	if _, _, pressed := ev.counts(); !slices.Equal(pressed, []string{"7"}) || ev.firstHeardSamples != 160 {
		t.Errorf("pressed %q, a frame of %d samples", pressed, ev.firstHeardSamples)
	}
	if err := phone.Hangup(t.Context()); err != nil || f.count("BYE") != 1 {
		t.Fatalf("hang-up: %v, %d BYE", err, f.count("BYE"))
	}
	sent, heard, _ := ev.counts()
	f.sendAudio(media)
	time.Sleep(100 * time.Millisecond)
	if s, h, _ := ev.counts(); s != sent || h != heard {
		t.Errorf("handed on after Hangup: sent %d then %d, heard %d then %d", sent, s, heard, h)
	}
	if err := phone.Hangup(t.Context()); err != nil {
		t.Errorf("second hang-up: %v", err)
	}
}

func TestAPhoneThatTheFarEndHungUpHangsUpWithoutError(t *testing.T) {
	f := newFarEnd(t, "")
	var ev events
	phone := NewPhone(ev.config(f))
	if err := phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.hangUp()
	eventually(t, "the call ended", func() bool { return phone.Speak(t.Context(), make([]int16, 480)) != nil })
	if err := phone.Hangup(t.Context()); err != nil || f.count("BYE") != 0 {
		t.Errorf("hang-up: %v, %d BYE; want none", err, f.count("BYE"))
	}
}

func TestAPhoneOfASilentFarEndReportsTheInactivity(t *testing.T) {
	f := newFarEnd(t, "")
	var ev events
	cfg := ev.config(f)
	cfg.MediaTimeout = 100 * time.Millisecond
	phone := NewPhone(cfg)
	if err := phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the BYE of the phone", func() bool { return f.count("BYE") == 1 })
	err := phone.Hangup(t.Context())
	if !errors.Is(err, ErrMediaInactive) || !strings.Contains(err.Error(), "100ms") {
		t.Fatalf("hang-up: %v, want the inactivity", err)
	}
	if again := phone.Hangup(t.Context()); !errors.Is(again, err) {
		t.Errorf("second hang-up: %v, first %v", again, err)
	}
}

func TestARefusedDialSaysWhyAndLeavesNothingToHangUp(t *testing.T) {
	f := newFarEnd(t, "486 Busy Here")
	var ev events
	phone := NewPhone(ev.config(f))
	if err := phone.Dial(t.Context()); err == nil || !strings.Contains(err.Error(), "486 Busy Here") {
		t.Fatalf("dial: %v", err)
	}
	if callID := f.inviteCallID(); phone.CallID() == "" || phone.CallID() != callID {
		t.Errorf("Call-ID %q after a refusal, want %q of the INVITE", phone.CallID(), callID)
	}
	if err := phone.Hangup(t.Context()); err != nil || f.count("BYE") != 0 {
		t.Errorf("hang-up after a refusal: %v, %d BYE", err, f.count("BYE"))
	}
	never := NewPhone(ev.config(f))
	if err := never.Hangup(t.Context()); err != nil || never.CallID() != "" {
		t.Errorf("hang-up of a phone that never dialed: %v, Call-ID %q", err, never.CallID())
	}
	if err := never.Speak(t.Context(), make([]int16, 480)); err == nil {
		t.Error("spoke without a call")
	}
	bad := ev.config(f)
	bad.Room = "sip:room@x\r\nVia: evil"
	if err := NewPhone(bad).Dial(t.Context()); err == nil {
		t.Error("dialed a room that breaks the header")
	}
}

func TestAPhoneHungUpWhileItDialsKeepsTheCallID(t *testing.T) {
	f := &farEnd{t: t, sip: loopback(t), media: loopback(t), hold: make(chan struct{})}
	go f.serve()
	var ev events
	phone := NewPhone(ev.config(f))
	dialed := make(chan error, 1)
	go func() { dialed <- phone.Dial(t.Context()) }()
	eventually(t, "the INVITE", func() bool { return f.count("INVITE") >= 1 })
	if err := phone.Hangup(t.Context()); err != nil {
		t.Fatalf("hang-up while dialing: %v", err)
	}
	close(f.hold)
	if err := <-dialed; err == nil || !strings.Contains(err.Error(), "hung up while it dialed") {
		t.Fatalf("dial: %v, want the hang-up", err)
	}
	if callID := f.inviteCallID(); phone.CallID() == "" || phone.CallID() != callID {
		t.Errorf("Call-ID %q, want %q of the INVITE", phone.CallID(), callID)
	}
	if n := f.count("BYE"); n != 1 {
		t.Errorf("%d BYE, want the call that was answered meanwhile ended", n)
	}
}
