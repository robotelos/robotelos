// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

// sipPeer is the proxy and the far end in one: it answers on one socket and has the audio on another.
type sipPeer struct {
	t          *testing.T
	sip, media *net.UDPConn

	mu       sync.Mutex
	behavior behavior
	from     netip.AddrPort
	requests []message
}

// behavior is how the far end answers.
type behavior struct {
	inviteStatus string // the final answer to the INVITE; empty: none
	lateAnswer   bool   // answers the INVITE only after a CANCEL
	byeLost      int    // so many BYE get no answer
	events       string // the payload type of telephone-event in the answer; empty: none
}

// The route set and the Contact of an answer that the lab core gave on 2026-12-17.
const farEnd = "sip:172.22.0.18:5094;transport=TCP"

var recorded = []string{
	"<sip:mt@172.22.0.21;lr;ftag=1;rm=7;did=55b.52e2>",
	"<sip:mt@172.22.0.20:6060;lr;ftag=1;did=55b.0bf>",
	"<sip:mo@172.22.0.20:6060;lr;ftag=1;did=55b.faf>",
	"<sip:mo@172.22.0.20:6060;lr;ftag=1;did=55b.eaf>",
	"<sip:mo@172.22.0.21;lr;ftag=1;rm=8;did=55b.42e2>",
}

func newSIPPeer(t *testing.T) *sipPeer {
	t.Helper()
	p := &sipPeer{t: t, sip: loopback(t), media: loopback(t), behavior: behavior{inviteStatus: "200 OK"}}
	go p.serve()
	return p
}

// behave changes how the far end answers from the next request on.
func (p *sipPeer) behave(b behavior) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.behavior = b
}

func loopback(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (p *sipPeer) serve() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := p.sip.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		m, ok := parseMessage(buf[:n])
		if !ok {
			p.t.Errorf("not a SIP message: %q", buf[:n])
			continue
		}
		p.mu.Lock()
		p.from = from
		now := p.behavior
		p.requests = append(p.requests, m)
		byes := 0
		for _, r := range p.requests {
			if r.method == "BYE" {
				byes++
			}
		}
		p.mu.Unlock()
		switch m.method {
		case "INVITE":
			p.answer(m, "100 Trying")
			p.answer(m, "180 Ringing")
			if !now.lateAnswer && now.inviteStatus != "" {
				p.answer(m, now.inviteStatus)
			}
		case "CANCEL":
			p.answer(m, "200 OK")
			p.answer(p.received("INVITE")[0], now.inviteStatus)
		case "BYE":
			if byes > now.byeLost {
				p.answer(m, "200 OK")
			}
		}
	}
}

func (p *sipPeer) answer(m message, status string) {
	var b strings.Builder
	fmt.Fprintf(&b, "SIP/2.0 %s\r\nVia: %s\r\nFrom: %s\r\nCall-ID: %s\r\nCSeq: %s\r\n", status, m.get("Via"), m.get("From"), m.get("Call-ID"), m.get("CSeq"))
	to := m.get("To")
	if !strings.Contains(to, "tag=") && !strings.HasPrefix(status, "100") {
		to += ";tag=far"
	}
	fmt.Fprintf(&b, "To: %s\r\n", to)
	body := ""
	if m.method == "INVITE" && strings.HasPrefix(status, "200") {
		port := p.media.LocalAddr().(*net.UDPAddr).Port
		p.mu.Lock()
		events := p.behavior.events
		p.mu.Unlock()
		formats, eventLines := "0", ""
		if events != "" {
			formats += " " + events
			eventLines = fmt.Sprintf("a=rtpmap:%s telephone-event/8000\r\na=fmtp:%s 0-16\r\n", events, events)
		}
		body = fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=Asterisk\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP %s\r\na=rtpmap:0 PCMU/8000\r\n%sa=ptime:20\r\na=maxptime:140\r\na=sendrecv\r\n", port, formats, eventLines)
		for _, route := range recorded {
			fmt.Fprintf(&b, "Record-Route: %s\r\n", route)
		}
		fmt.Fprintf(&b, "Contact: <%s>\r\nContent-Type: application/sdp\r\n", farEnd)
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n%s", len(body), body)
	p.send(b.String())
}

func (p *sipPeer) send(text string) {
	p.mu.Lock()
	to := p.from
	p.mu.Unlock()
	_, _ = p.sip.WriteToUDPAddrPort([]byte(text), to)
}

func (p *sipPeer) received(method string) []message {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []message
	for _, m := range p.requests {
		if m.method == method {
			out = append(out, m)
		}
	}
	return out
}

func (p *sipPeer) await(method string, n int) []message {
	p.t.Helper()
	eventually(p.t, fmt.Sprintf("%d %s", n, method), func() bool { return len(p.received(method)) >= n })
	return p.received(method)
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

type frames struct {
	mu  sync.Mutex
	at  []time.Time
	pcm [][]int16
}

func (f *frames) add(at time.Time, pcm []int16) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at, f.pcm = append(f.at, at), append(f.pcm, pcm)
}

func (f *frames) all() [][]int16 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]int16(nil), f.pcm...)
}

func testPhone(t *testing.T, p *sipPeer) (phone *Phone, heard *frames) {
	t.Helper()
	heard = &frames{}
	phone = NewPhone(PhoneConfig{
		Proxy: p.sip.LocalAddr().(*net.UDPAddr).AddrPort(), Room: "sip:room@ims.example",
		Line: Line{Identity: "sip:alice@ims.example", Address: netip.MustParseAddrPort("127.0.0.1:0"), Route: "<sip:orig@172.22.0.20:6060;lr>,<sip:second@x;lr>"},
		Log:  slog.New(slog.DiscardHandler), Heard: heard.add,
	})
	phone.repeat, phone.byeLimit, phone.inviteLimit = 20*time.Millisecond, 400*time.Millisecond, time.Second
	t.Cleanup(func() { _ = phone.Hangup(context.Background()) })
	return phone, heard
}

func TestAPhoneCallsThroughTheProxyAndKeepsTheRouteOfTheAnswer(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	if err := phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	invite := p.await("INVITE", 1)[0]
	if invite.uri != "sip:room@ims.example" || invite.get("Route") != "<sip:orig@172.22.0.20:6060;lr>,<sip:second@x;lr>" ||
		invite.get("P-Preferred-Identity") != "<sip:alice@ims.example>" || !strings.HasPrefix(invite.get("Contact"), "<sip:lab@127.0.0.1:") {
		t.Errorf("INVITE %s %v", invite.uri, invite.headers)
	}
	if !strings.Contains(invite.body, "RTP/AVP 0 101\r\n") || !strings.Contains(invite.body, "a=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-16\r\n") || invite.get("Content-Length") != strconv.Itoa(len(invite.body)) {
		t.Errorf("offer %q, Content-Length %s", invite.body, invite.get("Content-Length"))
	}
	checkDialog := func(m message, cseq string) {
		t.Helper()
		if m.uri != farEnd {
			t.Errorf("%s target %s, want %s", m.method, m.uri, farEnd)
		}
		want := strings.Join([]string{recorded[4], recorded[3], recorded[2], recorded[1], recorded[0]}, ", ")
		if got := m.all("Route"); len(got) != 1 || got[0] != want {
			t.Errorf("%s routes %q, want the answer's in reverse order", m.method, got)
		}
		if !strings.HasSuffix(m.get("To"), ";tag=far") || m.get("CSeq") != cseq || m.get("Call-ID") != phone.CallID() {
			t.Errorf("%s outside the dialog: %v", m.method, m.headers)
		}
	}
	checkDialog(p.await("ACK", 1)[0], "1 ACK")

	// The far end repeats its answer when the ACK was lost.
	p.answer(invite, "200 OK")
	checkDialog(p.await("ACK", 2)[1], "1 ACK")

	p.behave(behavior{byeLost: 2})
	if err := phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	byes := p.received("BYE")
	if len(byes) != 3 {
		t.Errorf("%d BYE, want 3: two were lost", len(byes))
	}
	checkDialog(byes[0], "2 BYE")
	if err := phone.Hangup(t.Context()); err != nil || len(p.received("BYE")) != len(byes) {
		t.Errorf("second hang-up: %v", err)
	}
}

func TestARefusedCallIsAcknowledgedAndSaysWhy(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "486 Busy Here"})
	phone, _ := testPhone(t, p)
	if err := phone.Dial(t.Context()); err == nil || !strings.Contains(err.Error(), "486 Busy Here") {
		t.Fatalf("dial: %v, want the status line", err)
	}
	ack := p.await("ACK", 1)[0]
	if ack.uri != "sip:room@ims.example" || ack.get("Via") != p.received("INVITE")[0].get("Via") {
		t.Errorf("the ACK of a refusal belongs to the INVITE: %s %v", ack.uri, ack.headers)
	}
	if err := phone.Hangup(t.Context()); err != nil || len(p.received("BYE")) != 0 {
		t.Errorf("hang-up without a call: %v, %d BYE", err, len(p.received("BYE")))
	}
}

func TestAnInviteIsRepeatedAndGivenUp(t *testing.T) {
	silent := loopback(t)
	phone, _ := testPhone(t, &sipPeer{t: t, sip: silent})
	phone.inviteLimit = 200 * time.Millisecond
	if err := phone.Dial(t.Context()); err == nil {
		t.Fatal("a call without an answer succeeded")
	}
	_ = silent.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	n := 0
	for buf := make([]byte, 4096); ; n++ {
		if _, err := silent.Read(buf); err != nil {
			break
		}
	}
	if n < 2 {
		t.Errorf("%d INVITE, want repeats", n)
	}
}

func TestACancelledDialEndsACallThatWasAnsweredMeanwhile(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", lateAnswer: true})
	phone, _ := testPhone(t, p)
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		p.await("INVITE", 1)
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	if err := phone.Dial(ctx); err == nil {
		t.Fatal("a cancelled dial succeeded")
	}
	if err := phone.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(p.received("CANCEL")) != 1 || len(p.await("ACK", 1)) == 0 || len(p.received("BYE")) != 1 {
		t.Errorf("CANCEL %d, ACK %d, BYE %d; want 1 each", len(p.received("CANCEL")), len(p.received("ACK")), len(p.received("BYE")))
	}
}

func TestAPhoneAnswersThePeersRequests(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	if err := phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.await("ACK", 1)
	answers := make(chan string, 8)
	probe := loopback(t)
	ask := func(method, callID string) string {
		t.Helper()
		text := fmt.Sprintf("%s sip:lab@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP a;branch=z9hG4bKx\r\nVia: SIP/2.0/UDP b;branch=z9hG4bKy\r\nFrom: <sip:room@x>;tag=far\r\nTo: <sip:alice@x>;tag=me\r\nCall-ID: %s\r\nCSeq: 9 %s\r\nContent-Length: 0\r\n\r\n", method, callID, method)
		p.mu.Lock()
		to := p.from
		p.mu.Unlock()
		if _, err := probe.WriteToUDPAddrPort([]byte(text), to); err != nil {
			t.Fatal(err)
		}
		go func() {
			buf := make([]byte, 4096)
			_ = probe.SetReadDeadline(time.Now().Add(2 * time.Second))
			n, _ := probe.Read(buf)
			answers <- string(buf[:n])
		}()
		return <-answers
	}
	for _, tc := range []struct{ method, callID, want string }{
		{"OPTIONS", "other", "SIP/2.0 200 "},
		{"INVITE", phone.CallID(), "SIP/2.0 488 "},
		{"MESSAGE", "other", "SIP/2.0 501 "},
		{"BYE", "other", "SIP/2.0 481 "},
		{"BYE", phone.CallID(), "SIP/2.0 200 "},
	} {
		got := ask(tc.method, tc.callID)
		if !strings.HasPrefix(got, tc.want) || strings.Count(got, "Via: ") != 2 || !strings.Contains(got, "CSeq: 9 "+tc.method) {
			t.Errorf("%s: %q, want %s", tc.method, got, tc.want)
		}
	}
	// The far end has hung up: nothing can be said and no BYE is owed.
	if err := phone.Speak(t.Context(), make([]int16, 4800)); err == nil {
		t.Error("spoke into a call that has ended")
	}
	if err := phone.Hangup(t.Context()); err != nil || len(p.received("BYE")) != 0 {
		t.Errorf("hang-up: %v, %d BYE; want none", err, len(p.received("BYE")))
	}
}

func TestAPhoneSendsPacedAudioWithSilenceBetweenSpeech(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	var sent frames
	phone.cfg.Sent = sent.add
	if err := phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	speech := make([]int16, 24000/2) // 500 ms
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

	_ = p.media.SetReadDeadline(time.Now().Add(5 * time.Second))
	var loud, quietAfter int
	var last *packet.Packet
	for buf := make([]byte, 2048); quietAfter < 3; {
		n, err := p.media.Read(buf)
		if err != nil {
			t.Fatalf("after %d loud and %d quiet frames: %v", loud, quietAfter, err)
		}
		var pkt packet.Packet
		if err := pkt.Unmarshal(append([]byte(nil), buf[:n]...)); err != nil || len(pkt.Payload) != 160 || pkt.PayloadType != 0 {
			t.Fatalf("not a PCMU frame of 20 ms: %v %v", err, pkt.Header)
		}
		if last != nil && (pkt.SequenceNumber != last.SequenceNumber+1 || (pkt.Timestamp-last.Timestamp)%160 != 0 || pkt.SSRC != last.SSRC) {
			t.Errorf("packet %v after %v", pkt.Header, last.Header)
		}
		last = &pkt
		switch v := rtp.DecodePCMU(pkt.Payload[80]); {
		case v > 7900 && v < 8700:
			loud++
			quietAfter = 0
		case v == 0 && loud > 0:
			quietAfter++
		case v != 0:
			t.Errorf("sample %d", v)
		}
	}
	if loud != 25 {
		t.Errorf("%d loud frames before the silence, want 25", loud)
	}
	eventually(t, "28 frames given to the recording", func() bool { return len(sent.all()) >= 28 })

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	if err := phone.Speak(ctx, speech); err == nil {
		t.Error("cancelled speech reported no error")
	}
}

func TestAPhoneHearsOnlyItsPeer(t *testing.T) {
	p := newSIPPeer(t)
	phone, heard := testPhone(t, p)
	if err := phone.Dial(t.Context()); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	_ = p.media.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, phoneMedia, err := p.media.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatal(err)
	}
	frame := func(seq uint16, v int16) []byte {
		payload := make([]byte, 160)
		for i := range payload {
			payload[i] = rtp.EncodePCMU(v)
		}
		b, err := (&packet.Packet{Version: 2, SequenceNumber: seq, Timestamp: uint32(seq) * 160, SSRC: 7, Payload: payload}).Marshal()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	foreign := loopback(t)
	for _, s := range []struct {
		from *net.UDPConn
		data []byte
	}{{foreign, frame(1, 9000)}, {p.media, frame(1, 4000)}, {p.media, frame(1, 9000)}, {p.media, []byte("x")}, {p.media, frame(2, 4000)}} {
		if _, err := s.from.WriteToUDPAddrPort(s.data, phoneMedia); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "two frames", func() bool { return len(heard.all()) >= 2 })
	time.Sleep(50 * time.Millisecond)
	got := heard.all()
	if len(got) != 2 {
		t.Fatalf("%d frames, want 2: no foreign source and no repeated packet", len(got))
	}
	for _, f := range got {
		if len(f) != 160 || f[0] < 3800 || f[0] > 4200 {
			t.Errorf("frame of %d samples, first %d", len(f), f[0])
		}
	}
}
