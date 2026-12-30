// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

// nextPacket reads the next packet that the phone sent and returns its payload type and, for audio, the middle sample of the frame.
func nextPacket(t *testing.T, p *sipPeer) (pt uint8, sample int16) {
	t.Helper()
	_ = p.media.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 2048)
	n, err := p.media.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	var pkt packet.Packet
	if err := pkt.Unmarshal(buf[:n]); err != nil {
		t.Fatal(err)
	}
	if pkt.PayloadType == packet.PayloadTypePCMU && len(pkt.Payload) == FrameSamples {
		sample = rtp.DecodePCMU(pkt.Payload[FrameSamples/2])
	}
	return pkt.PayloadType, sample
}

func near(v, want int16) bool { return v > want-400 && v < want+400 }

func constant(n int, v int16) []int16 {
	pcm := make([]int16, n)
	for i := range pcm {
		pcm[i] = v
	}
	return pcm
}

func TestACallStreamsWrittenFramesAndHearsTheFarEnd(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	call := dial(t, phone)
	to := phoneMedia(t, p)
	for seq := uint16(1); seq <= 5; seq++ { // the far end talks
		if _, err := p.media.WriteToUDPAddrPort(pcmuPacket(t, seq), to); err != nil {
			t.Fatal(err)
		}
	}
	frame := constant(FrameSamples, 6000)
	for range 10 { // the phone talks, live
		if err := call.Write(frame); err != nil {
			t.Fatal(err)
		}
		time.Sleep(FrameDuration)
	}
	for loud := 0; loud < 10; {
		if _, v := nextPacket(t, p); near(v, 6000) {
			loud++
		}
	}
	eventually(t, "the five frames of the far end", func() bool { return len(rec.heard.all()) >= 5 })
	for _, f := range rec.heard.all() {
		if len(f) != FrameSamples || !near(f[0], 4000) {
			t.Errorf("heard a frame of %d samples, first %d; want what the far end sent", len(f), f[0])
		}
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatalf("hang-up: %v", err)
	}
	if err := call.Err(); !errors.Is(err, ErrHungUp) {
		t.Errorf("reason %v, want ErrHungUp", err)
	}
	if ends := rec.ends(); len(ends) != 1 || !errors.Is(ends[0], ErrHungUp) || len(p.await("BYE", 1)) != 1 {
		t.Errorf("ended %v, %d BYE; want one end with ErrHungUp and one BYE", ends, len(p.received("BYE")))
	}
}

func TestFramesWrittenDuringPlayFollowItAndAFullBufferSaysSoAtOnce(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	if err := call.Write(make([]int16, 100)); err == nil {
		t.Error("took a frame of 100 samples")
	}
	played := make(chan error, 1)
	go func() { played <- call.Play(t.Context(), constant(10*FrameSamples, 8300)) }()
	for begun := false; !begun; { // until Play has begun
		_, v := nextPacket(t, p)
		begun = near(v, 8300)
	}
	began := time.Now()
	for i := range writeBuffer {
		if err := call.Write(constant(FrameSamples, 5000)); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	if err := call.Write(constant(FrameSamples, 5000)); !errors.Is(err, ErrBufferFull) {
		t.Errorf("a write into a full buffer: %v, want ErrBufferFull", err)
	}
	if took := time.Since(began); took > 10*time.Millisecond {
		t.Errorf("%d writes took %v: Write must not wait", writeBuffer+1, took)
	}
	if err := <-played; err != nil {
		t.Fatalf("play: %v", err)
	}
	played8300, written := 1, 0
	_, v := nextPacket(t, p)
	for ; near(v, 8300); _, v = nextPacket(t, p) {
		played8300++
	}
	for ; near(v, 5000); _, v = nextPacket(t, p) {
		written++
	}
	if played8300 != 10 || written != writeBuffer || v != 0 {
		t.Errorf("%d played, then %d written frames, then %d; want 10, %d and silence", played8300, written, v, writeBuffer)
	}
}

func TestPlayWaitsUntilTheKeysHaveBeenSent(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", events: "101"})
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	keyed := make(chan error, 1)
	go func() { keyed <- call.SendDTMF(t.Context(), "5") }()
	for pressed := false; !pressed; { // until the key is pressed
		pt, _ := nextPacket(t, p)
		pressed = pt == offeredEvents
	}
	played := make(chan error, 1)
	go func() { played <- call.Play(t.Context(), constant(5*FrameSamples, 8300)) }()
	events, loud := 1, 0
	for loud < 5 {
		switch pt, v := nextPacket(t, p); {
		case pt == offeredEvents:
			events++
		case near(v, 8300):
			if events < keyUpdates+endRepeats {
				t.Fatalf("speech after %d of %d key packets", events, keyUpdates+endRepeats)
			}
			loud++
		}
	}
	if err := <-keyed; err != nil {
		t.Errorf("keys: %v", err)
	}
	if err := <-played; err != nil {
		t.Errorf("play: %v", err)
	}
}

func TestAPhoneMakesOneCallAtATimeAndSeveralInARow(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	var stillBusy atomic.Int32
	rec.onEnded = func() {
		if _, err := phone.Dial(context.Background(), room); errors.Is(err, ErrBusy) {
			stillBusy.Add(1)
		}
	}
	first := dial(t, phone)
	if call, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrBusy) || call != nil {
		t.Fatalf("a second dial during a call: %v, want ErrBusy", err)
	}
	if err := first.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-first.Done():
	default:
		t.Error("Done is open after Hangup")
	}
	second := dial(t, phone)
	if second.ID() == first.ID() {
		t.Error("two calls with one Call-ID")
	}
	if err := second.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ends := rec.ends(); len(ends) != 2 || rec.answered != 2 || stillBusy.Load() != 2 {
		t.Errorf("ended %v, answered %d, busy inside Ended %d; want two of each", ends, rec.answered, stillBusy.Load())
	}
}

func TestEndInsideACallbackEndsTheCall(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	var current atomic.Pointer[Call]
	rec.onAudio = func() {
		if c := current.Load(); c != nil {
			c.End()
		}
	}
	call := dial(t, phone)
	current.Store(call)
	if _, err := p.media.WriteToUDPAddrPort(pcmuPacket(t, 1), phoneMedia(t, p)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-call.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("End inside Audio did not end the call")
	}
	if err := call.Err(); !errors.Is(err, ErrHungUp) || len(p.received("BYE")) != 1 {
		t.Errorf("reason %v, %d BYE; want ErrHungUp and one BYE", err, len(p.received("BYE")))
	}
}

func TestAnEndedCallTakesNothingMore(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", events: "101"})
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	if call.Err() != nil {
		t.Errorf("a call that goes on has the reason %v", call.Err())
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := call.Write(make([]int16, FrameSamples)); !errors.Is(err, ErrEnded) {
		t.Errorf("write: %v", err)
	}
	if err := call.Play(t.Context(), make([]int16, FrameSamples)); !errors.Is(err, ErrEnded) {
		t.Errorf("play: %v", err)
	}
	if err := call.SendDTMF(t.Context(), "1"); !errors.Is(err, ErrEnded) {
		t.Errorf("keys: %v", err)
	}
}

func TestUnsafeAddressesAreRefused(t *testing.T) {
	p := newSIPPeer(t)
	valid := Config{Bind: netip.MustParseAddrPort("127.0.0.1:0"), Proxy: p.sip.LocalAddr().(*net.UDPAddr).AddrPort(), Identity: "sip:alice@x", Route: testRoute}
	for name, change := range map[string]func(*Config){
		"identity with a header":   func(c *Config) { c.Identity = "sip:alice@x>\r\nVia: SIP/2.0/UDP evil" },
		"identity with a space":    func(c *Config) { c.Identity = "sip:alice @x" },
		"identity with a bracket":  func(c *Config) { c.Identity = "<sip:alice@x>" },
		"no identity":              func(c *Config) { c.Identity = "" },
		"route with a header":      func(c *Config) { c.Route = []string{"<sip:a;lr>\nMax-Forwards: 1"} },
		"route with a nul":         func(c *Config) { c.Route = []string{"<sip:a;lr>\x00"} },
		"an empty route entry":     func(c *Config) { c.Route = []string{""} },
		"no proxy":                 func(c *Config) { c.Proxy = netip.AddrPort{} },
		"an IPv6 address":          func(c *Config) { c.Bind = netip.MustParseAddrPort("[::1]:0") },
		"a negative media timeout": func(c *Config) { c.MediaTimeout = -time.Second },
	} {
		cfg := valid
		change(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	phone, rec := testPhone(t, p)
	for _, target := range []string{"", "sip:room@x\r\nVia: SIP/2.0/UDP evil", "sip:room@x>", "sip:room @x", "sip:room@x\x7f", "sip:a@x\tb"} {
		if call, err := phone.Dial(t.Context(), target); err == nil || call != nil {
			t.Errorf("dialed %q", target)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(p.received("INVITE")); n != 0 || len(rec.ends()) != 0 {
		t.Errorf("%d INVITE and %d ends for targets that were refused", n, len(rec.ends()))
	}
	dial(t, phone) // the phone is still free
}

func TestNewFillsInWhatIsLeftOut(t *testing.T) {
	phone, err := New(Config{Bind: netip.MustParseAddrPort("127.0.0.1:5060"), Proxy: netip.MustParseAddrPort("127.0.0.1:5061"), Identity: "sip:a@x"})
	if err != nil {
		t.Fatal(err)
	}
	if phone.cfg.Listener == nil || phone.cfg.Log == nil {
		t.Error("a nil Listener or Log was kept")
	}
	var _ Listener = NopListener{}
	_ = slog.Default()
}
