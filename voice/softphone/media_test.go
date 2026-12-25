// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

// phoneMedia waits for the first packet of the phone and returns where it came from.
func phoneMedia(t *testing.T, p *sipPeer) netip.AddrPort {
	t.Helper()
	from, _ := firstPhonePacket(t, p)
	return from
}

// firstPhonePacket waits for the first packet of the phone and returns where it came from and the packet.
func firstPhonePacket(t *testing.T, p *sipPeer) (netip.AddrPort, *packet.Packet) {
	t.Helper()
	_ = p.media.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 2048)
	n, from, err := p.media.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatal(err)
	}
	_ = p.media.SetReadDeadline(time.Time{})
	var pkt packet.Packet
	if err := pkt.Unmarshal(append([]byte(nil), buf[:n]...)); err != nil {
		t.Fatal(err)
	}
	return from, &pkt
}

func pcmuPacket(t *testing.T, seq uint16) []byte {
	t.Helper()
	payload := make([]byte, 160)
	for i := range payload {
		payload[i] = rtp.EncodePCMU(4000)
	}
	b, err := (&packet.Packet{Version: 2, SequenceNumber: seq, Timestamp: uint32(seq) * 160, SSRC: 7, Payload: payload}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func eventPacket(t *testing.T, pt uint8, seq uint16, ts uint32, code byte, end bool, duration uint16) []byte {
	t.Helper()
	flags := byte(10)
	if end {
		flags |= 0x80
	}
	b, err := (&packet.Packet{
		Version: 2, PayloadType: pt, SequenceNumber: seq, Timestamp: ts, SSRC: 7,
		Payload: []byte{code, flags, byte(duration >> 8), byte(duration)},
	}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestASilentFarEndIsHungUpAfterTheMediaLimit(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	phone.cfg.MediaTimeout = 150 * time.Millisecond
	began := time.Now()
	call := dial(t, phone)
	p.await("BYE", 1) // without a hang-up: the far end never sent a packet
	if took := time.Since(began); took < 150*time.Millisecond {
		t.Errorf("hung up after %v, before the limit", took)
	}
	if err := call.Play(t.Context(), make([]int16, 1600)); err == nil {
		t.Error("spoke into a call that has ended")
	}
	err := call.Hangup(t.Context())
	if !errors.Is(err, ErrMediaInactive) || !strings.Contains(err.Error(), "150ms") {
		t.Fatalf("hang-up: %v, want the inactivity and its limit", err)
	}
	if again := call.Hangup(t.Context()); !errors.Is(again, ErrMediaInactive) || len(p.received("BYE")) != 1 {
		t.Errorf("second hang-up: %v, %d BYE; want the same error and one BYE", again, len(p.received("BYE")))
	}
	if ends := rec.ends(); len(ends) != 1 || !errors.Is(ends[0], ErrMediaInactive) || !errors.Is(call.Err(), ErrMediaInactive) {
		t.Errorf("ended %v, reason %v; want ErrMediaInactive once", ends, call.Err())
	}
}

func TestAMediaLimitWhoseByeIsLostReportsBoth(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", byeLost: 1000})
	phone, _ := testPhone(t, p)
	phone.cfg.MediaTimeout = 100 * time.Millisecond
	call := dial(t, phone)
	p.await("BYE", 1)
	err := call.Hangup(t.Context())
	if !errors.Is(err, ErrMediaInactive) || !strings.Contains(err.Error(), "not answered") {
		t.Fatalf("hang-up: %v, want the inactivity and the lost BYE", err)
	}
}

func TestAFarEndThatKeepsSendingKeepsTheCallButRepeatsDoNot(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", events: "101"})
	phone, _ := testPhone(t, p)
	phone.cfg.MediaTimeout = 150 * time.Millisecond
	call := dial(t, phone)
	to := phoneMedia(t, p)
	send := func(data []byte) {
		if _, err := p.media.WriteToUDPAddrPort(data, to); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	seq := uint16(1)
	for ; seq <= 15; seq++ { // 300 ms of audio
		send(pcmuPacket(t, seq))
	}
	for ; seq <= 30; seq++ { // 300 ms of a held key
		send(eventPacket(t, 101, seq, 5000, 5, false, 160))
	}
	if n := len(p.received("BYE")); n != 0 {
		t.Fatalf("%d BYE while the far end sent packets", n)
	}
	repeated := pcmuPacket(t, 3)
	for range 25 { // 500 ms of late packets only
		send(repeated)
	}
	p.await("BYE", 1)
	if err := call.Hangup(t.Context()); !errors.Is(err, ErrMediaInactive) {
		t.Errorf("hang-up: %v, want the inactivity", err)
	}
}

func TestWithoutAMediaLimitASilentCallStays(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	time.Sleep(300 * time.Millisecond)
	if n := len(p.received("BYE")); n != 0 {
		t.Fatalf("%d BYE without a limit", n)
	}
	if err := call.Hangup(t.Context()); err != nil || len(p.received("BYE")) != 1 {
		t.Errorf("hang-up: %v, %d BYE", err, len(p.received("BYE")))
	}
}

func TestTheAnswerNamesItsTelephoneEvents(t *testing.T) {
	for name, tc := range map[string]struct {
		sdp    string
		events int
	}{
		"none":            {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n", -1},
		"ours":            {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0 101\r\na=rtpmap:101 telephone-event/8000\r\n", 101},
		"its own number":  {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 8 0 96\r\na=rtpmap:96 TELEPHONE-EVENT/8000\r\n", 96},
		"not in the list": {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0\r\na=rtpmap:101 telephone-event/8000\r\n", -1},
	} {
		answer, err := sdpPeer(tc.sdp)
		peer, events := answer.peer, answer.events
		if err != nil || peer != netip.MustParseAddrPort("127.0.0.1:4000") || events != tc.events {
			t.Errorf("%s: %v %d %v, want events %d", name, peer, events, err, tc.events)
		}
	}
}

func TestAPhoneSendsKeysAsTelephoneEventsInItsAudioStream(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", events: "96"})
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	if err := call.SendDTMF(t.Context(), "1x"); err == nil {
		t.Error("sent a key that does not exist")
	}
	_, first := firstPhonePacket(t, p) // the audio flows before the keys
	if first.PayloadType != 0 {
		t.Fatalf("first packet of payload type %d, want audio", first.PayloadType)
	}
	if err := call.SendDTMF(t.Context(), "5#"); err != nil {
		t.Fatal(err)
	}
	_ = p.media.SetReadDeadline(time.Now().Add(5 * time.Second))
	audio, last := first, first // the key may come right after it
	type press struct {
		code      byte
		ts        uint32
		updates   int
		ends      int
		marked    bool
		durations []uint16
	}
	var presses []*press
	for buf := make([]byte, 2048); len(presses) < 2 || presses[1].ends < 3; {
		n, err := p.media.Read(buf)
		if err != nil {
			t.Fatalf("after %d presses: %v", len(presses), err)
		}
		var pkt packet.Packet
		if err := pkt.Unmarshal(append([]byte(nil), buf[:n]...)); err != nil {
			t.Fatal(err)
		}
		if last != nil && (pkt.SequenceNumber != last.SequenceNumber+1 || pkt.SSRC != last.SSRC) {
			t.Errorf("packet %v after %v: one stream", pkt.Header, last.Header)
		}
		last = &pkt
		switch pkt.PayloadType {
		case 0:
			audio = &pkt
			continue
		case 96:
		default:
			t.Fatalf("payload type %d", pkt.PayloadType)
		}
		if len(pkt.Payload) != 4 {
			t.Fatalf("event payload %x", pkt.Payload)
		}
		if len(presses) == 0 || presses[len(presses)-1].ts != pkt.Timestamp {
			if len(presses) == 0 && (audio == nil || pkt.Timestamp-audio.Timestamp != 160) {
				t.Errorf("event at %d after audio %v: on the clock of the audio", pkt.Timestamp, audio)
			}
			presses = append(presses, &press{code: pkt.Payload[0], ts: pkt.Timestamp, marked: pkt.Marker})
		}
		cur := presses[len(presses)-1]
		if pkt.Payload[0] != cur.code {
			t.Errorf("code %d inside the press of %d", pkt.Payload[0], cur.code)
		}
		cur.durations = append(cur.durations, uint16(pkt.Payload[2])<<8|uint16(pkt.Payload[3]))
		switch {
		case pkt.Payload[1]&0x80 != 0:
			cur.ends++
		case cur.ends > 0:
			t.Error("an update after the end")
		default:
			cur.updates++
		}
	}
	for i, want := range []byte{5, 11} {
		got := presses[i]
		if got.code != want || got.ends != 3 || got.updates == 0 || !got.marked || !slices.IsSorted(got.durations) {
			t.Errorf("press %d: %+v, want code %d, updates, three ends, a marker and growing durations", i, got, want)
		}
	}

	_ = p.media.SetReadDeadline(time.Now().Add(time.Second))
	for buf := make([]byte, 2048); ; {
		n, err := p.media.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		var pkt packet.Packet
		if pkt.Unmarshal(append([]byte(nil), buf[:n]...)) == nil && pkt.PayloadType == 0 {
			break // the audio goes on
		}
	}
}

func TestAPhoneWithoutTelephoneEventsInTheAnswerStillTalks(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	if err := call.SendDTMF(t.Context(), "1"); !errors.Is(err, ErrNoTelephoneEvent) {
		t.Errorf("send: %v, want ErrNoTelephoneEvent", err)
	}
	if err := call.Play(t.Context(), make([]int16, 800)); err != nil {
		t.Errorf("speak: %v", err)
	}
}

func TestAPhoneReportsEachKeyPressOnceAndNotAsAudio(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", events: "101"})
	phone, rec := testPhone(t, p)
	dial(t, phone)
	to := phoneMedia(t, p)
	var packets [][]byte
	seq := uint16(10)
	for _, ts := range []uint32{1000, 3000} { // the same key twice
		for i := range 3 {
			packets = append(packets, eventPacket(t, 101, seq, ts, 7, false, uint16(i+1)*160))
			seq++
		}
		for range 3 {
			packets = append(packets, eventPacket(t, 101, seq, ts, 7, true, 480))
			seq++
		}
	}
	packets = append(packets, packets[1], eventPacket(t, 99, seq, 5000, 3, true, 480), pcmuPacket(t, seq+1))
	for _, data := range packets {
		if _, err := p.media.WriteToUDPAddrPort(data, to); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "a frame of audio", func() bool { return len(rec.heard.all()) >= 1 })
	time.Sleep(50 * time.Millisecond)
	if got := rec.pressed(); !slices.Equal(got, []string{"7", "7"}) {
		t.Errorf("pressed %q, want 7 twice", got)
	}
	if n := len(rec.heard.all()); n != 1 {
		t.Errorf("%d frames heard, want 1: events are not audio", n)
	}
}

// farEndHangsUp sends the BYE of the far end and waits until the call has ended.
func farEndHangsUp(t *testing.T, p *sipPeer, call *Call) {
	t.Helper()
	p.send(fmt.Sprintf("BYE sip:lab@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP a;branch=z9hG4bKfar\r\nFrom: <sip:room@x>;tag=far\r\nTo: <sip:alice@x>;tag=me\r\nCall-ID: %s\r\nCSeq: 9 BYE\r\nContent-Length: 0\r\n\r\n", call.ID()))
	select {
	case <-call.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the phone did not take the BYE of the far end")
	}
}

func TestAKeyOnTheOfferedTypeIsHeardWhenTheAnswerNamesAnother(t *testing.T) {
	for name, tc := range map[string]struct {
		answer string
		want   []string
	}{
		"answer 96":        {"96", []string{"4", "6"}}, // 101 as offered, 96 as answered
		"no events at all": {"", nil},                  // then neither 101 nor 96 is a key
	} {
		t.Run(name, func(t *testing.T) {
			p := newSIPPeer(t)
			p.behave(behavior{inviteStatus: "200 OK", events: tc.answer})
			phone, rec := testPhone(t, p)
			dial(t, phone)
			to := phoneMedia(t, p)
			for _, data := range [][]byte{
				eventPacket(t, offeredEvents, 1, 1000, 4, true, 480),
				eventPacket(t, 96, 2, 3000, 6, true, 480),
				pcmuPacket(t, 3),
			} {
				if _, err := p.media.WriteToUDPAddrPort(data, to); err != nil {
					t.Fatal(err)
				}
			}
			eventually(t, "a frame of audio", func() bool { return len(rec.heard.all()) >= 1 })
			time.Sleep(50 * time.Millisecond)
			if got := rec.pressed(); !slices.Equal(got, tc.want) {
				t.Errorf("pressed %q, want %q", got, tc.want)
			}
			if n := len(rec.heard.all()); n != 1 {
				t.Errorf("%d frames heard, want 1", n)
			}
		})
	}
}

func TestSendDTMFStopsWhenItsContextEnds(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", events: "101"})
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := call.SendDTMF(ctx, "0123456789"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("send: %v, want the deadline", err)
	}
	if err := call.SendDTMF(t.Context(), "1"); err != nil {
		t.Errorf("a later send: %v", err)
	}
}

func TestSendDTMFFailsWhenTheCallHasEnded(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", events: "101"})
	phone, _ := testPhone(t, p)
	call := dial(t, phone)
	farEndHangsUp(t, p, call)
	if err := call.SendDTMF(t.Context(), "1"); err == nil || !strings.Contains(err.Error(), "ended") {
		t.Errorf("send: %v, want the end of the call", err)
	}
}

func TestACallThatEndedBeforeTheMediaLimitIsNotInactive(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	phone.cfg.MediaTimeout = 100 * time.Millisecond
	call := dial(t, phone)
	farEndHangsUp(t, p, call)
	time.Sleep(250 * time.Millisecond) // the limit passes
	if err := call.Hangup(t.Context()); err != nil || len(p.received("BYE")) != 0 {
		t.Errorf("hang-up: %v, %d BYE; want no error and no BYE", err, len(p.received("BYE")))
	}
}

func TestHangupDoesNotWaitPastItsContextForTheByeOfTheMediaLimit(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", byeLost: 1000})
	phone, _ := testPhone(t, p)
	phone.cfg.MediaTimeout = 50 * time.Millisecond
	phone.byeLimit = time.Second
	call := dial(t, phone)
	p.await("BYE", 1)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	err := call.Hangup(ctx)
	if took := time.Since(began); took > 500*time.Millisecond {
		t.Errorf("hang-up took %v", took)
	}
	if !errors.Is(err, ErrMediaInactive) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("hang-up: %v, want the inactivity and the deadline of the BYE", err)
	}
	if again := call.Hangup(t.Context()); !errors.Is(again, ErrMediaInactive) {
		t.Errorf("second hang-up: %v", again)
	}
}

func TestTheAnswerIsReadOnlyWhereItCounts(t *testing.T) {
	for name, tc := range map[string]struct {
		sdp    string
		peer   string
		events int
	}{
		"events only in video": {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0\r\nm=video 5000 RTP/AVP 101\r\na=rtpmap:101 telephone-event/8000\r\n", "127.0.0.1:4000", -1},
		"events on 8":          {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0 8\r\na=rtpmap:8 telephone-event/8000\r\n", "127.0.0.1:4000", -1},
		"events on 0":          {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0\r\na=rtpmap:0 telephone-event/8000\r\n", "127.0.0.1:4000", -1},
		"events above 127":     {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0 128\r\na=rtpmap:128 telephone-event/8000\r\n", "127.0.0.1:4000", -1},
		"one channel named":    {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0 101\r\na=rtpmap:101 telephone-event/8000/1\r\n", "127.0.0.1:4000", 101},
		"c= of the audio":      {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0\r\nc=IN IP4 127.0.0.2\r\n", "127.0.0.2:4000", -1},
		"c= of a later video":  {"c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 0\r\nm=video 5000 RTP/AVP 31\r\nc=IN IP4 127.0.0.3\r\n", "127.0.0.1:4000", -1},
	} {
		answer, err := sdpPeer(tc.sdp)
		peer, events := answer.peer, answer.events
		if err != nil || peer != netip.MustParseAddrPort(tc.peer) || events != tc.events {
			t.Errorf("%s: %v %d %v, want %s and events %d", name, peer, events, err, tc.peer, tc.events)
		}
	}
}
