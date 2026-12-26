// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

// TestMain shortens the SIP timers of sipgo once, before any test runs: T1 20 ms, so that requests repeat after 20, 60 and
// 140 ms and a transaction that has a 2xx keeps it for 1.28 s (64*T1).
func TestMain(m *testing.M) {
	sip.SetTimers(20*time.Millisecond, 160*time.Millisecond, 100*time.Millisecond)
	os.Exit(m.Run())
}

// sipPeer is the proxy and the far end in one: it answers on one socket and has the audio on another.
type sipPeer struct {
	t          *testing.T
	sip, media *net.UDPConn

	mu        sync.Mutex
	behavior  behavior
	from      netip.AddrPort
	requests  []message
	registrar *registrar                                        // answers REGISTER when set; nil: REGISTER gets no answer
	notifier  *regNotifier                                      // answers SUBSCRIBE and hears the answers to NOTIFY when set; nil: SUBSCRIBE gets no answer
	options   func(p *sipPeer, m message)                       // answers OPTIONS when set; nil: OPTIONS gets no answer
	stun      func(p *sipPeer, req []byte, from netip.AddrPort) // answers a STUN request when set; nil: none
	stuns     []stunDatagram                                    // every STUN datagram, in order
}

// stunDatagram is a STUN datagram that the peer received.
type stunDatagram struct {
	data []byte
	from netip.AddrPort
}

// behavior is how the far end answers.
type behavior struct {
	inviteStatus string // the final answer to the INVITE; empty: none
	lateAnswer   bool   // answers the INVITE only after a CANCEL
	byeLost      int    // so many BYE get no answer
	audio        string // the audio formats of the answer, in its order ("8", "8 0"); empty: "0"
	events       string // the payload type of telephone-event in the answer; empty: none
	sections     string // further lines of the SDP of the answer, after its audio section
	fork         bool   // a second endpoint answers the INVITE too, right after the first, with its own tag and Contact
	rtcp         string // the RTCP lines of the audio section of the answer; empty: a=rtcp-mux, so that no RTCP goes to a port of another test
	noRTCP       bool   // the answer has no RTCP line at all
	port         int    // the audio port of the answer when it is not the one of media
}

// forkEnd is the Contact of the second endpoint, which answers with the tag "fork".
const forkEnd = "sip:172.22.0.19:5094;transport=TCP"

// The route set and the Contact of an answer that the lab core gave on 2026-12-17.
const farEnd = "sip:172.22.0.18:5094;transport=TCP"

var recorded = []string{
	"<sip:mt@172.22.0.21;lr;ftag=1;rm=7;did=55b.52e2>",
	"<sip:mt@172.22.0.20:6060;lr;ftag=1;did=55b.0bf>",
	"<sip:mo@172.22.0.20:6060;lr;ftag=1;did=55b.faf>",
	"<sip:mo@172.22.0.20:6060;lr;ftag=1;did=55b.eaf>",
	"<sip:mo@172.22.0.21;lr;ftag=1;rm=8;did=55b.42e2>",
}

// room is the target that the tests dial, and testRoute the Service-Route of the test phone.
const room = "sip:room@ims.example"

var testRoute = []string{"<sip:orig@172.22.0.20:6060;lr>", "<sip:second@x;lr>"}

func newSIPPeer(t *testing.T) *sipPeer {
	t.Helper()
	return newSIPPeerOn(t, loopback(t))
}

// newSIPPeerOn is a far end whose audio is on media.
func newSIPPeerOn(t *testing.T, media *net.UDPConn) *sipPeer {
	t.Helper()
	p := &sipPeer{t: t, sip: loopback(t), media: media, behavior: behavior{inviteStatus: "200 OK"}}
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
		if testIsStun(buf[:n]) {
			d := stunDatagram{data: slices.Clone(buf[:n]), from: from}
			p.mu.Lock()
			p.stuns = append(p.stuns, d)
			answer := p.stun
			p.mu.Unlock()
			if answer != nil {
				answer(p, d.data, from)
			}
			continue
		}
		m, ok := parseMessage(buf[:n])
		if !ok {
			p.t.Errorf("not a SIP message: %q", buf[:n])
			continue
		}
		p.mu.Lock()
		p.from = from
		now, reg, notifier, options := p.behavior, p.registrar, p.notifier, p.options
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
				if now.fork {
					p.answerAs(m, now.inviteStatus, "fork", forkEnd)
				}
			}
		case "CANCEL":
			p.answer(m, "200 OK")
			p.answer(p.received("INVITE")[0], now.inviteStatus)
		case "BYE":
			if byes > now.byeLost {
				p.answer(m, "200 OK")
			}
		case "REGISTER":
			if reg != nil {
				reg.handle(p, m)
			}
		case "SUBSCRIBE":
			if notifier != nil {
				notifier.handle(p, m)
			}
		case "OPTIONS":
			if options != nil {
				options(p, m)
			}
		case "":
			if notifier != nil {
				notifier.answered(m)
			}
		}
	}
}

func (p *sipPeer) answer(m message, status string) { p.answerAs(m, status, "far", farEnd) }

// answerAs answers m as the endpoint with the To tag and the Contact given.
func (p *sipPeer) answerAs(m message, status, tag, contact string) {
	var b strings.Builder
	fmt.Fprintf(&b, "SIP/2.0 %s\r\nVia: %s\r\nFrom: %s\r\nCall-ID: %s\r\nCSeq: %s\r\n", status, m.get("Via"), m.get("From"), m.get("Call-ID"), m.get("CSeq"))
	to := m.get("To")
	if !strings.Contains(to, "tag=") && !strings.HasPrefix(status, "100") {
		to += ";tag=" + tag
	}
	fmt.Fprintf(&b, "To: %s\r\n", to)
	body := ""
	if m.method == "INVITE" && strings.HasPrefix(status, "200") {
		p.mu.Lock()
		now := p.behavior
		p.mu.Unlock()
		port, audio, events, control := now.port, now.audio, now.events, now.rtcp
		if port == 0 {
			port = p.media.LocalAddr().(*net.UDPAddr).Port
		}
		if audio == "" {
			audio = "0"
		}
		if control == "" && !now.noRTCP {
			control = "a=rtcp-mux\r\n"
		}
		formats, eventLines := audio, ""
		var maps strings.Builder
		for f := range strings.FieldsSeq(audio) {
			switch f {
			case "0":
				maps.WriteString("a=rtpmap:0 PCMU/8000\r\n")
			case "8":
				maps.WriteString("a=rtpmap:8 PCMA/8000\r\n")
			}
		}
		if events != "" {
			formats += " " + events
			eventLines = fmt.Sprintf("a=rtpmap:%s telephone-event/8000\r\na=fmtp:%s 0-16\r\n", events, events)
		}
		body = fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=Asterisk\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP %s\r\n%s%sa=ptime:20\r\na=maxptime:140\r\na=sendrecv\r\n", port, formats, maps.String(), eventLines) + control + now.sections
		for _, route := range recorded {
			fmt.Fprintf(&b, "Record-Route: %s\r\n", route)
		}
		fmt.Fprintf(&b, "Contact: <%s>\r\nContent-Type: application/sdp\r\n", contact)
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

// recorder is the Listener of the tests: it keeps every event. onAudio and onEnded are set before Dial.
type recorder struct {
	heard, sent frames
	onAudio     func()
	onEnded     func()

	mu             sync.Mutex
	digits         []string
	rang, answered int
	ended          []error
}

func (r *recorder) Ringing() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rang++
}

func (r *recorder) Answered() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answered++
}

func (r *recorder) Audio(at time.Time, pcm []int16) {
	r.heard.add(at, pcm)
	if r.onAudio != nil {
		r.onAudio()
	}
}

func (r *recorder) Sent(at time.Time, pcm []int16) { r.sent.add(at, pcm) }

func (r *recorder) Digit(_ time.Time, digit string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.digits = append(r.digits, digit)
}

func (r *recorder) Ended(err error) {
	if r.onEnded != nil {
		r.onEnded()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ended = append(r.ended, err)
}

func (r *recorder) RegistrationChanged(Registration) {}

func (r *recorder) pressed() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.digits)
}

func (r *recorder) ends() []error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ended)
}

func testPhone(t *testing.T, p *sipPeer) (phone *Phone, rec *recorder) {
	t.Helper()
	rec = &recorder{}
	phone, err := New(Config{
		Bind: netip.MustParseAddrPort("127.0.0.1:0"), Proxy: p.sip.LocalAddr().(*net.UDPAddr).AddrPort(),
		Identity: "sip:alice@ims.example", Route: testRoute, Log: slog.New(slog.DiscardHandler), Listener: rec,
	})
	if err != nil {
		t.Fatal(err)
	}
	phone.byeLimit, phone.inviteLimit = 400*time.Millisecond, time.Second
	return phone, rec
}

// dial calls the room and hangs up when the test ends.
func dial(t *testing.T, phone *Phone) *Call {
	t.Helper()
	call, err := phone.Dial(t.Context(), room)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = call.Hangup(context.Background()) })
	return call
}

func TestAPhoneCallsThroughTheProxyAndKeepsTheRouteOfTheAnswer(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	call := dial(t, phone)
	invite := p.await("INVITE", 1)[0]
	if invite.uri != room || invite.get("Route") != "<sip:orig@172.22.0.20:6060;lr>, <sip:second@x;lr>" ||
		invite.get("P-Preferred-Identity") != "<sip:alice@ims.example>" || !strings.HasPrefix(invite.get("Contact"), "<sip:lab@127.0.0.1:") {
		t.Errorf("INVITE %s %v", invite.uri, invite.headers)
	}
	if !strings.Contains(invite.body, "RTP/AVP 0 8 101\r\n") || !strings.Contains(invite.body, "a=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-16\r\n") || invite.get("Content-Length") != strconv.Itoa(len(invite.body)) {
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
		if !strings.HasSuffix(m.get("To"), ";tag=far") || m.get("CSeq") != cseq || m.get("Call-ID") != call.ID() {
			t.Errorf("%s outside the dialog: %v", m.method, m.headers)
		}
	}
	checkDialog(p.await("ACK", 1)[0], "1 ACK")
	rec.mu.Lock()
	rang, answered := rec.rang, rec.answered
	rec.mu.Unlock()
	if rang != 1 || answered != 1 {
		t.Errorf("ringing %d, answered %d; want one each", rang, answered)
	}

	// The far end repeats its answer when the ACK was lost.
	p.answer(invite, "200 OK")
	checkDialog(p.await("ACK", 2)[1], "1 ACK")

	p.behave(behavior{byeLost: 2})
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	byes := p.received("BYE")
	if len(byes) != 3 {
		t.Errorf("%d BYE, want 3: two were lost", len(byes))
	}
	checkDialog(byes[0], "2 BYE")
	if err := call.Hangup(t.Context()); err != nil || len(p.received("BYE")) != len(byes) {
		t.Errorf("second hang-up: %v", err)
	}
}

func TestARefusedCallIsAcknowledgedAndSaysWhy(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "486 Busy Here"})
	phone, rec := testPhone(t, p)
	call, err := phone.Dial(t.Context(), room)
	if err == nil || !strings.Contains(err.Error(), "486 Busy Here") || call != nil {
		t.Fatalf("dial: %v, want the status line and no call", err)
	}
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Status != 486 || refused.Reason != "Busy Here" {
		t.Errorf("dial: %#v, want a RefusedError with 486", err)
	}
	ack := p.await("ACK", 1)[0]
	if ack.uri != room || ack.get("Via") != p.received("INVITE")[0].get("Via") {
		t.Errorf("the ACK of a refusal belongs to the INVITE: %s %v", ack.uri, ack.headers)
	}
	if ends := rec.ends(); len(ends) != 1 || !errors.As(ends[0], &refused) || rec.answered != 0 || len(p.received("BYE")) != 0 {
		t.Errorf("ended %v, answered %d, %d BYE; want one end with the refusal, no answer and no BYE", ends, rec.answered, len(p.received("BYE")))
	}
}

func TestAFailedDialNamesItsCallID(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "486 Busy Here"})
	phone, _ := testPhone(t, p)
	_, err := phone.Dial(t.Context(), room)
	var failed *DialError
	if !errors.As(err, &failed) || failed.CallID == "" || failed.CallID != p.await("INVITE", 1)[0].get("Call-ID") {
		t.Fatalf("dial: %#v, want a DialError with the Call-ID of the INVITE", err)
	}
	var refused *RefusedError
	if err.Error() != failed.Err.Error() || !errors.As(err, &refused) || refused.Status != 486 {
		t.Errorf("dial: %q, want the text and the refusal inside", err)
	}
}

func TestAFarEndThatHangsUpWhileItRingsIsCancelled(t *testing.T) {
	for name, tc := range map[string]struct {
		final string
		byes  int
	}{
		"the CANCEL is taken":          {"487 Request Terminated", 0},
		"an answer crosses the CANCEL": {"200 OK", 1},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSIPPeer(t)
			p.behave(behavior{inviteStatus: tc.final, lateAnswer: true})
			phone, rec := testPhone(t, p)
			go func() {
				id := p.await("INVITE", 1)[0].get("Call-ID")
				p.send(fmt.Sprintf("BYE sip:lab@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP a;branch=z9hG4bKfar\r\nFrom: <sip:room@x>;tag=far\r\nTo: <sip:alice@x>;tag=me\r\nCall-ID: %s\r\nCSeq: 9 BYE\r\nContent-Length: 0\r\n\r\n", id))
			}()
			call, err := phone.Dial(t.Context(), room)
			if !errors.Is(err, ErrRemoteHangup) || call != nil {
				t.Fatalf("dial: %v, want ErrRemoteHangup and no call", err)
			}
			// Dial returns right after it sent the ACK: wait until the far end has it.
			p.await("ACK", 1)
			if len(p.received("CANCEL")) != 1 || len(p.received("ACK")) != 1 || len(p.received("BYE")) != tc.byes {
				t.Errorf("CANCEL %d, ACK %d, BYE %d; want 1, 1 and %d", len(p.received("CANCEL")), len(p.received("ACK")), len(p.received("BYE")), tc.byes)
			}
			if ends := rec.ends(); len(ends) != 1 || !errors.Is(ends[0], ErrRemoteHangup) || rec.answered != 0 {
				t.Errorf("ended %v, answered %d; want one end with ErrRemoteHangup and no answer", ends, rec.answered)
			}
		})
	}
}

func TestAnInviteIsRepeatedAndGivenUp(t *testing.T) {
	silent := loopback(t)
	phone, _ := testPhone(t, &sipPeer{t: t, sip: silent})
	phone.inviteLimit = 200 * time.Millisecond
	if _, err := phone.Dial(t.Context(), room); err == nil {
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
	phone, rec := testPhone(t, p)
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		p.await("INVITE", 1)
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	if _, err := phone.Dial(ctx, room); err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled dial: %v", err)
	}
	// Dial has cleaned up before it returned: the BYE went out with a context of its own.
	if len(p.received("CANCEL")) != 1 || len(p.await("ACK", 1)) != 1 || len(p.received("BYE")) != 1 {
		t.Errorf("CANCEL %d, ACK %d, BYE %d; want 1 each", len(p.received("CANCEL")), len(p.received("ACK")), len(p.received("BYE")))
	}
	if ends := rec.ends(); len(ends) != 1 || rec.answered != 0 {
		t.Errorf("ended %v, answered %d; want one end and no answer", ends, rec.answered)
	}
}

func TestAPhoneAnswersThePeersRequests(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	call := dial(t, phone)
	p.await("ACK", 1)
	answers := make(chan string, 8)
	probe := loopback(t)
	ask := func(method, callID string) string {
		t.Helper()
		// Each request has a branch of its own: with the same branch, sent-by and method it would be a repeat of the one before
		// (RFC 3261, 17.2.3).
		text := fmt.Sprintf("%s sip:lab@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP a;branch=z9hG4bKx%s%s\r\nVia: SIP/2.0/UDP b;branch=z9hG4bKy\r\nFrom: <sip:room@x>;tag=far\r\nTo: <sip:alice@x>;tag=me\r\nCall-ID: %s\r\nCSeq: 9 %s\r\nContent-Length: 0\r\n\r\n", method, method, callID, callID, method)
		p.mu.Lock()
		to := p.from
		p.mu.Unlock()
		if _, err := probe.WriteToUDPAddrPort([]byte(text), to); err != nil {
			t.Fatal(err)
		}
		go func() {
			buf := make([]byte, 4096)
			_ = probe.SetReadDeadline(time.Now().Add(2 * time.Second))
			for { // skip repeats of an earlier answer: the phone repeats a refused INVITE's answer until an ACK, which the probe never sends
				n, err := probe.Read(buf)
				if err != nil || strings.Contains(string(buf[:n]), "CSeq: 9 "+method+"\r\n") {
					answers <- string(buf[:n])
					return
				}
			}
		}()
		return <-answers
	}
	for _, tc := range []struct{ method, callID, want string }{
		{"OPTIONS", "other", "SIP/2.0 200 "},
		{"INVITE", call.ID(), "SIP/2.0 488 "},
		{"MESSAGE", "other", "SIP/2.0 501 "},
		{"BYE", "other", "SIP/2.0 481 "},
		{"BYE", call.ID(), "SIP/2.0 200 "},
	} {
		got := ask(tc.method, tc.callID)
		if !strings.HasPrefix(got, tc.want) || strings.Count(got, "Via: ") != 2 || !strings.Contains(got, "CSeq: 9 "+tc.method) {
			t.Errorf("%s: %q, want %s", tc.method, got, tc.want)
		}
	}
	// The far end has hung up: nothing can be said and no BYE is owed.
	if err := call.Play(t.Context(), make([]int16, 1600)); err == nil {
		t.Error("spoke into a call that has ended")
	}
	if err := call.Hangup(t.Context()); err != nil || len(p.received("BYE")) != 0 {
		t.Errorf("hang-up: %v, %d BYE; want none", err, len(p.received("BYE")))
	}
	if err := call.Err(); !errors.Is(err, ErrRemoteHangup) {
		t.Errorf("reason %v, want ErrRemoteHangup", err)
	}
	if ends := rec.ends(); len(ends) != 1 || !errors.Is(ends[0], ErrRemoteHangup) {
		t.Errorf("ended %v, want once with ErrRemoteHangup", ends)
	}
}

func TestAPhoneSendsPacedAudioWithSilenceBetweenSpeech(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	call := dial(t, phone)
	speech := make([]int16, SampleRate/2) // 500 ms
	for i := range speech {
		speech[i] = 8300
	}
	began := time.Now()
	if err := call.Play(t.Context(), speech); err != nil {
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
	eventually(t, "28 frames given to the recording", func() bool { return len(rec.sent.all()) >= 28 })

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	if err := call.Play(ctx, speech); err == nil {
		t.Error("cancelled speech reported no error")
	}
}

func TestAPhoneHearsOnlyItsPeer(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	dial(t, phone)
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
	eventually(t, "two frames", func() bool { return len(rec.heard.all()) >= 2 })
	time.Sleep(50 * time.Millisecond)
	got := rec.heard.all()
	if len(got) != 2 {
		t.Fatalf("%d frames, want 2: no foreign source and no repeated packet", len(got))
	}
	for _, f := range got {
		if len(f) != 160 || f[0] < 3800 || f[0] > 4200 {
			t.Errorf("frame of %d samples, first %d", len(f), f[0])
		}
	}
}

func TestAMessageThatIsNotSIPIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"no end of the headers": "BYE sip:a@b SIP/2.0\r\nCSeq: 1 BYE\r\n",
		"one word":              "BYE\r\n\r\n",
		"a status of letters":   "SIP/2.0 OK fine\r\n\r\n",
		"another protocol":      "GET / HTTP/1.1\r\n\r\n",
		"a header with no name": "SIP/2.0 200 OK\r\nCSeq\r\n\r\n",
	} {
		if m, ok := parseMessage([]byte(text)); ok {
			t.Errorf("%s was read as %+v", name, m)
		}
	}
}

func TestShortHeaderNamesAndRoutesAreRead(t *testing.T) {
	m, ok := parseMessage([]byte("SIP/2.0 200 OK\r\ni: call-1\r\nm: sip:room@x:5094;expires=60\r\n" +
		"Record-Route: <sip:a;lr;x=\"1,2\">, <sip:b;lr>\r\nRecord-Route: <sip:c;lr>\r\n\r\n"))
	if !ok || m.get("Call-ID") != "call-1" || m.get("CSeq") != "" {
		t.Fatalf("%+v %v", m, ok)
	}
	if got := m.contactURI(); got != "sip:room@x:5094" {
		t.Errorf("contact %q: a parameter after a URI without brackets belongs to the header", got)
	}
	if got, want := m.recordRoute(), []string{`<sip:a;lr;x="1,2">`, "<sip:b;lr>", "<sip:c;lr>"}; !slices.Equal(got, want) {
		t.Errorf("routes %q, want %q", got, want)
	}
}

func TestAnAnswerWithoutAnAudioAddressIsRefused(t *testing.T) {
	for name, sdp := range map[string]string{
		"no address":    "m=audio 4000 RTP/AVP 0\r\n",
		"no audio":      "c=IN IP4 127.0.0.1\r\n",
		"a closed line": "c=IN IP4 127.0.0.1\r\nm=audio 0 RTP/AVP 0\r\n",
		"another codec": "c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 18\r\n",
		"any address":   "c=IN IP4 0.0.0.0\r\nm=audio 4000 RTP/AVP 0\r\n",
	} {
		if answer, err := sdpPeer(sdp); err == nil {
			t.Errorf("%s: audio goes to %v", name, answer.peer)
		}
	}
}

func TestAHangUpThatIsNotAnsweredIsReported(t *testing.T) {
	for _, gone := range []bool{false, true} {
		p := newSIPPeer(t)
		phone, _ := testPhone(t, p)
		call := dial(t, phone)
		p.behave(behavior{byeLost: 1000})
		ctx, cancel := context.WithCancel(t.Context())
		if gone {
			cancel()
		}
		err := call.Hangup(ctx)
		cancel()
		if err == nil || errors.Is(err, context.Canceled) != gone {
			t.Errorf("request gone %v: %v", gone, err)
		}
		if n := len(p.await("BYE", 1)); !gone && n < 2 {
			t.Errorf("%d BYE, want repeats", n)
		}
		// A hang-up that gave up with its context leaves the BYE to the call, which reports it when it is torn down.
		if again := call.Hangup(t.Context()); !strings.Contains(again.Error(), "not answered") || !errors.Is(again, ErrHungUp) {
			t.Errorf("the second hang-up says %v, the first said %v", again, err)
		}
	}
}

func TestAPhoneWhoseAddressIsTakenSaysSo(t *testing.T) {
	taken := loopback(t)
	phone, rec := testPhone(t, newSIPPeer(t))
	phone.cfg.Bind = taken.LocalAddr().(*net.UDPAddr).AddrPort()
	if _, err := phone.Dial(t.Context(), room); err == nil || !strings.Contains(err.Error(), "bind the SIP address") {
		t.Fatalf("dial: %v", err)
	}
	if _, err := phone.Dial(t.Context(), room); errors.Is(err, ErrBusy) || len(rec.ends()) != 2 {
		t.Errorf("a second dial: %v, %d ends; want the phone free again and one end per dial", err, len(rec.ends()))
	}
}

// tagged returns the requests of method that the far end received in the dialog of the To tag.
func (p *sipPeer) tagged(method, tag string) []message {
	var out []message
	for _, m := range p.received(method) {
		if strings.HasSuffix(m.get("To"), ";tag="+tag) {
			out = append(out, m)
		}
	}
	return out
}

func TestAnInviteWithTheRouteOfTheLabFitsInOneUDPPacket(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	phone.cfg.Route = recorded
	dial(t, phone)
	if invite := p.await("INVITE", 1)[0]; invite.size >= 1300 || invite.get("Route") != strings.Join(recorded, ", ") {
		t.Errorf("INVITE of %d bytes with Route %q; want below 1300 bytes and the route as given", invite.size, invite.get("Route"))
	}
}

func TestAnInviteTooLargeForUDPIsRefusedBeforeItIsSent(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	phone.cfg.Route = []string{"<sip:" + strings.Repeat("a", 1300) + "@x;lr>"}
	call, err := phone.Dial(t.Context(), room)
	var failed *DialError
	if !errors.As(err, &failed) || call != nil || !strings.Contains(err.Error(), "more than the 1300 bytes") {
		t.Fatalf("dial: %v, want a DialError that names the limit of 1300 bytes", err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(p.received("INVITE")); n != 0 || len(rec.ends()) != 1 {
		t.Errorf("%d INVITE reached the far end, %d ends; want none and one", n, len(rec.ends()))
	}
}

func TestASecondAnswerOfAnotherForkIsAcknowledgedAndHungUp(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", fork: true})
	phone, rec := testPhone(t, p)
	call := dial(t, phone)
	eventually(t, "an ACK and a BYE in the dialog of the fork", func() bool {
		return len(p.tagged("ACK", "fork")) > 0 && len(p.tagged("BYE", "fork")) > 0
	})
	if bye := p.tagged("BYE", "fork")[0]; bye.uri != forkEnd || bye.get("Call-ID") != call.ID() {
		t.Errorf("BYE of the fork to %s in call %s, want %s in %s", bye.uri, bye.get("Call-ID"), forkEnd, call.ID())
	}
	rec.mu.Lock()
	answered := rec.answered
	rec.mu.Unlock()
	select {
	case <-call.Done():
		t.Fatalf("the call ended with the fork: %v", call.Err())
	default:
	}
	if len(p.tagged("ACK", "far")) == 0 || len(p.tagged("BYE", "far")) != 0 || answered != 1 {
		t.Errorf("ACK %d and BYE %d in the first dialog, answered %d; want the first answer kept", len(p.tagged("ACK", "far")), len(p.tagged("BYE", "far")), answered)
	}
	if err := call.Hangup(t.Context()); err != nil || len(p.tagged("BYE", "far")) != 1 {
		t.Errorf("hang-up: %v, %d BYE in the first dialog; want one", err, len(p.tagged("BYE", "far")))
	}
}

func TestAnAnswerAfterTheInviteTransactionIsStillAcknowledged(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	dial(t, phone)
	invite := p.await("INVITE", 1)[0]
	p.await("ACK", 1)
	time.Sleep(1500 * time.Millisecond) // longer than 64*T1 (1.28 s): the INVITE transaction of the phone has ended
	p.answer(invite, "200 OK")
	if ack := p.await("ACK", 2)[1]; !strings.HasSuffix(ack.get("To"), ";tag=far") {
		t.Errorf("the repeated answer got the ACK %v", ack.headers)
	}
	p.answerAs(invite, "200 OK", "late", forkEnd)
	eventually(t, "an ACK and a BYE in the dialog of the late fork", func() bool {
		return len(p.tagged("ACK", "late")) > 0 && len(p.tagged("BYE", "late")) > 0
	})
}
