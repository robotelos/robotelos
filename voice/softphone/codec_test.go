// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

// audioPacketOf is a packet of the far end with payload type pt and 160 samples of the level, coded by enc.
func audioPacketOf(t *testing.T, pt uint8, seq uint16, level int16, enc func(int16) byte) []byte {
	t.Helper()
	payload := make([]byte, FrameSamples)
	for i := range payload {
		payload[i] = enc(level)
	}
	b, err := (&packet.Packet{Version: 2, PayloadType: pt, SequenceNumber: seq, Timestamp: uint32(seq) * FrameSamples, SSRC: 7, Payload: payload}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// dialAnswered dials a far end that answers with the audio formats (and telephone-event events, when not empty).
func dialAnswered(t *testing.T, audio, events string) (*sipPeer, *recorder, *Call, netip.AddrPort) {
	t.Helper()
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", audio: audio, events: events})
	phone, rec := testPhone(t, p)
	call := dial(t, phone)
	return p, rec, call, phoneMedia(t, p)
}

func TestTheOfferNamesPCMUAndPCMA(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	dial(t, phone)
	body := p.await("INVITE", 1)[0].body
	for _, want := range []string{"RTP/AVP 0 8 101\r\n", "a=rtpmap:0 PCMU/8000\r\n", "a=rtpmap:8 PCMA/8000\r\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("offer %q lacks %q", body, want)
		}
	}
}

func TestTheAnswerChoosesTheCodecAndItsOrderWins(t *testing.T) {
	for name, tc := range map[string]struct {
		sdp   string
		codec codec
	}{
		"PCMU only":        {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0\r\n", pcmu},
		"PCMA only":        {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 8\r\n", pcma},
		"PCMU first":       {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0 8\r\n", pcmu},
		"PCMA first":       {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 8 0\r\n", pcma},
		"another is first": {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 18 8 0 101\r\n", pcma},
	} {
		answer, err := sdpPeer(tc.sdp)
		got := answer.codec
		if err != nil || got.payloadType != tc.codec.payloadType {
			t.Errorf("%s: codec %d, %v, want %d", name, got.payloadType, err, tc.codec.payloadType)
		}
	}
}

func TestAnAnswerWithNeitherCodecNamesBoth(t *testing.T) {
	_, err := sdpPeer("c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 18 101\r\n")
	if err == nil || !strings.Contains(err.Error(), "neither PCMU nor PCMA") {
		t.Errorf("error %v, want one that names both codecs", err)
	}
	_, err = sdpPeer("m=audio 4000 RTP/AVP 8\r\n")
	if err == nil || !strings.Contains(err.Error(), "no audio address") {
		t.Errorf("error %v, want the missing address", err)
	}
}

func TestADialWithNeitherCodecFailsAndHangsUp(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", audio: "18"})
	phone, rec := testPhone(t, p)
	_, err := phone.Dial(t.Context(), room)
	if err == nil || !strings.Contains(err.Error(), "neither PCMU nor PCMA") {
		t.Fatalf("dial: %v, want the codecs named", err)
	}
	p.await("ACK", 1)
	p.await("BYE", 1)
	if n := len(rec.heard.all()); n != 0 || len(rec.sent.all()) != 0 {
		t.Errorf("%d frames heard, %d sent: nothing is played", n, len(rec.sent.all()))
	}
}

func TestAPCMAAnswerIsHeardAndSentAsALaw(t *testing.T) {
	p, rec, call, to := dialAnswered(t, "8", "")
	_, first := firstPhonePacket(t, p)
	if first.PayloadType != 8 {
		t.Fatalf("first packet of payload type %d, want 8 (PCMA)", first.PayloadType)
	}
	for seq := uint16(1); seq <= 3; seq++ {
		if _, err := p.media.WriteToUDPAddrPort(audioPacketOf(t, 8, seq, 1000, rtp.EncodePCMA), to); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "frames of audio", func() bool { return len(rec.heard.all()) >= 3 })
	for _, f := range rec.heard.all() {
		if len(f) != FrameSamples || !near(f[0], 1000) || f[0] != rtp.DecodePCMA(rtp.EncodePCMA(1000)) {
			t.Fatalf("frame of %d samples starting %d, want 20 ms decoded from A-law", len(f), f[0])
		}
	}
	done := make(chan error, 1)
	go func() { done <- call.Play(t.Context(), constant(FrameSamples*5, 1000)) }()
	loud := false
	for deadline := time.Now().Add(3 * time.Second); !loud && time.Now().Before(deadline); {
		_, pkt := firstPhonePacket(t, p)
		if pkt.PayloadType != 8 {
			t.Fatalf("sent payload type %d, want 8", pkt.PayloadType)
		}
		if v := rtp.DecodePCMA(pkt.Payload[FrameSamples/2]); near(v, 1000) {
			loud = rtp.EncodePCMA(1000) == pkt.Payload[FrameSamples/2]
		}
	}
	if !loud {
		t.Error("no packet carried the A-law audio that was played")
	}
	if err := <-done; err != nil {
		t.Errorf("play: %v", err)
	}
	var heardBack bool
	for _, f := range rec.sent.all() {
		heardBack = heardBack || f[FrameSamples/2] == rtp.DecodePCMA(rtp.EncodePCMA(1000))
	}
	if !heardBack {
		t.Error("the Listener was not told of the sent audio, decoded from A-law")
	}
}

func TestAPCMUAnswerStaysPCMU(t *testing.T) {
	p, _, _, _ := dialAnswered(t, "0", "")
	if _, first := firstPhonePacket(t, p); first.PayloadType != 0 {
		t.Errorf("payload type %d, want 0", first.PayloadType)
	}
}

func TestBothOrdersOfTheAnswerAreFollowed(t *testing.T) {
	for audio, want := range map[string]uint8{"0 8": 0, "8 0": 8} {
		p, _, _, _ := dialAnswered(t, audio, "")
		if _, first := firstPhonePacket(t, p); first.PayloadType != want {
			t.Errorf("answer %q: payload type %d, want %d", audio, first.PayloadType, want)
		}
	}
}

func TestTheOtherAudioTypeIsDroppedAndDoesNotFeedTheWatchdog(t *testing.T) {
	r := watched(t) // a PCMU call that hangs up after 300 ms without a packet that counts
	// PT 8 comes, though PCMU was chosen: every packet is new, but none is played, and for the watchdog the far end is silent.
	// The BYE must come while they are still being sent; if they counted, it would only follow after the last one.
	seq := uint16(0)
	r.repeatUntilBye(50, func() {
		seq++
		r.write(audioPacketOf(t, 8, seq, 4000, rtp.EncodePCMA))
	})
	r.byeFollows()
	if n := r.play.buf.Stats().Pushed; n != 0 {
		t.Errorf("%d packets of the other payload type reached the buffer", n)
	}
	if n := len(r.rec.heard.all()); n != 0 {
		t.Errorf("%d frames heard from packets of the other payload type", n)
	}
}

func TestWriteSendsALawOnAnALawCall(t *testing.T) {
	p, _, call, _ := dialAnswered(t, "8", "")
	frame := constant(FrameSamples, 6000)
	want := rtp.EncodePCMA(6000)
	var got *packet.Packet
	for deadline := time.Now().Add(3 * time.Second); got == nil && time.Now().Before(deadline); {
		if err := call.Write(frame); err != nil && !errors.Is(err, ErrBufferFull) {
			t.Fatal(err)
		}
		_, pkt := firstPhonePacket(t, p)
		if pkt.PayloadType != 8 {
			t.Fatalf("payload type %d, want 8", pkt.PayloadType)
		}
		if len(pkt.Payload) == FrameSamples && pkt.Payload[0] != rtp.EncodePCMA(0) {
			got = pkt // not the silence
		}
	}
	if got == nil {
		t.Fatal("no packet carried the written audio")
	}
	for i, b := range got.Payload {
		if b != want {
			t.Fatalf("byte %d is %#x, want the A-law code %#x of the written sample", i, b, want)
		}
	}
}

func TestADialWithSectionsConnectsWithAnALawOnlyAnswer(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", audio: "8"})
	phone, _ := testPhone(t, p)
	call, err := phone.Dial(t.Context(), room, WithMediaSections(channel()))
	if err != nil {
		t.Fatalf("dial: %v, want an A-law answer to connect", err)
	}
	defer func() { _ = call.Hangup(t.Context()) }()
	if _, first := firstPhonePacket(t, p); first.PayloadType != 8 {
		t.Errorf("payload type %d, want 8", first.PayloadType)
	}
}

func TestTheSilenceFrameFollowsTheCodec(t *testing.T) {
	for name, tc := range map[string]struct {
		audio string
		pt    uint8
		code  byte
	}{"PCMA": {"8", 8, 0xD5}, "PCMU": {"0", 0, 0xFF}} {
		p, _, _, _ := dialAnswered(t, tc.audio, "")
		_, first := firstPhonePacket(t, p)
		if first.PayloadType != tc.pt || len(first.Payload) != FrameSamples {
			t.Fatalf("%s: payload type %d with %d bytes", name, first.PayloadType, len(first.Payload))
		}
		for i, b := range first.Payload {
			if b != tc.code {
				t.Fatalf("%s: byte %d of the silence is %#x, want %#x", name, i, b, tc.code)
			}
		}
	}
}

func TestAPacketOfTheOtherAudioTypeIsNotPlayed(t *testing.T) {
	for name, tc := range map[string]struct {
		audio    string
		wrong    uint8
		wrongEnc func(int16) byte
		ok       uint8
		okEnc    func(int16) byte
		okDec    func(byte) int16
	}{
		"PCMA chosen": {"8", 0, rtp.EncodePCMU, 8, rtp.EncodePCMA, rtp.DecodePCMA},
		"PCMU chosen": {"0", 8, rtp.EncodePCMA, 0, rtp.EncodePCMU, rtp.DecodePCMU},
	} {
		p, rec, _, to := dialAnswered(t, tc.audio, "")
		sendTo := func(pt uint8, seq uint16, enc func(int16) byte) {
			if _, err := p.media.WriteToUDPAddrPort(audioPacketOf(t, pt, seq, 3000, enc), to); err != nil {
				t.Fatal(err)
			}
		}
		sendTo(tc.wrong, 1, tc.wrongEnc)
		sendTo(tc.ok, 2, tc.okEnc) // the barrier: the packets are read in order
		eventually(t, name+": the frame of the chosen type", func() bool { return len(rec.heard.all()) >= 1 })
		time.Sleep(100 * time.Millisecond)
		got := rec.heard.all()
		want := tc.okDec(tc.okEnc(3000))
		if len(got) != 1 || got[0][0] != want {
			t.Errorf("%s: %d frames heard, first %v, want one of %d", name, len(got), got[0][:1], want)
		}
	}
}

func TestKeysWorkWithAnALawAnswer(t *testing.T) {
	p, rec, call, to := dialAnswered(t, "8", "101")
	for i, end := range []bool{false, true, true, true} {
		if _, err := p.media.WriteToUDPAddrPort(eventPacket(t, 101, uint16(i+1), 1000, 5, end, 480), to); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the key", func() bool { return len(rec.pressed()) == 1 })
	if got := rec.pressed(); got[0] != "5" || len(rec.heard.all()) != 0 {
		t.Errorf("pressed %q, %d frames: a key is no audio", got, len(rec.heard.all()))
	}
	if err := call.SendDTMF(t.Context(), "1"); err != nil {
		t.Fatal(err)
	}
	sawKey := false
	for deadline := time.Now().Add(3 * time.Second); !sawKey && time.Now().Before(deadline); {
		_, pkt := firstPhonePacket(t, p)
		switch pkt.PayloadType {
		case 101:
			sawKey = true
		case 8:
		default:
			t.Fatalf("payload type %d", pkt.PayloadType)
		}
	}
	if !sawKey {
		t.Error("no key was sent")
	}
}
