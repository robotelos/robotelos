// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// regNotifier is the S-CSCF of the reg event package in the tests (RFC 3680, TS 24.229 5.1.1.3). It reads SUBSCRIBE with the
// parser of the tests, not with sipgo. Each new SUBSCRIBE transaction takes the next step; once they are used up, a SUBSCRIBE is
// taken for 600000 s. It keeps the answers of the phone to the NOTIFY requests that the tests send.
type regNotifier struct {
	t *testing.T

	mu         sync.Mutex
	steps      []subStep
	answers    map[string]string // branch: the answer, for repeats
	subscribes []message         // the new transactions, in order
	responses  []message         // every answer of the phone, to NOTIFY or otherwise
}

// subStep answers one new SUBSCRIBE transaction; an empty answer is none.
type subStep func(m message) string

func newRegNotifier(t *testing.T, p *sipPeer, steps ...subStep) *regNotifier {
	t.Helper()
	n := &regNotifier{t: t, steps: steps, answers: map[string]string{}}
	p.mu.Lock()
	p.notifier = n
	p.mu.Unlock()
	return n
}

func (n *regNotifier) handle(p *sipPeer, m message) {
	branch := viaBranch(m)
	n.mu.Lock()
	if answer, ok := n.answers[branch]; ok {
		n.mu.Unlock()
		if answer != "" {
			p.send(answer)
		}
		return
	}
	step := subAccept(600000)
	if len(n.subscribes) < len(n.steps) {
		step = n.steps[len(n.subscribes)]
	}
	n.subscribes = append(n.subscribes, m)
	n.mu.Unlock()
	answer := step(m)
	n.mu.Lock()
	n.answers[branch] = answer
	n.mu.Unlock()
	if answer != "" {
		p.send(answer)
	}
}

// answerNow answers m now and every repeat of it from then on.
func (n *regNotifier) answerNow(p *sipPeer, m message, answer string) {
	n.mu.Lock()
	n.answers[viaBranch(m)] = answer
	n.mu.Unlock()
	p.send(answer)
}

func (n *regNotifier) answered(m message) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.responses = append(n.responses, m)
}

func (n *regNotifier) subscriptions() []message {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]message(nil), n.subscribes...)
}

func (n *regNotifier) await(k int) []message {
	n.t.Helper()
	eventually(n.t, fmt.Sprintf("%d SUBSCRIBE", k), func() bool { return len(n.subscriptions()) >= k })
	return n.subscriptions()
}

func (n *regNotifier) responsesTo(branch string) []message {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []message
	for _, m := range n.responses {
		if viaBranch(m) == branch {
			out = append(out, m)
		}
	}
	return out
}

// statusOf waits for the answer of the phone to the NOTIFY with branch and returns its status.
func (n *regNotifier) statusOf(branch string) int {
	n.t.Helper()
	eventually(n.t, "the answer to NOTIFY "+branch, func() bool { return len(n.responsesTo(branch)) > 0 })
	return n.responsesTo(branch)[0].status
}

func subReply(m message, status string, extra ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "SIP/2.0 %s\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=notifier\r\nCall-ID: %s\r\nCSeq: %s\r\n", status, m.get("Via"), m.get("From"), withoutTag(m.get("To")), m.get("Call-ID"), m.get("CSeq"))
	for _, h := range extra {
		b.WriteString(h + "\r\n")
	}
	b.WriteString("Content-Length: 0\r\n\r\n")
	return b.String()
}

func withoutTag(v string) string {
	before, _, _ := strings.Cut(v, ";tag=")
	return before
}

// subAccept takes a SUBSCRIBE for expires seconds, from the remote target of the notifier.
func subAccept(expires int) subStep {
	return func(m message) string {
		return subReply(m, "200 OK", fmt.Sprintf("Expires: %d", expires), "Contact: <sip:scscf@127.0.0.1:6060>")
	}
}

func subStatus(line string) subStep { return func(m message) string { return subReply(m, line) } }

func subSilent(message) string { return "" }

var notifyCount atomic.Int64

// notifyOf writes a NOTIFY in the dialog of the SUBSCRIBE sub, with the branch given.
func notifyOf(sub message, callID string, cseq int, branch, event, state, body string) string {
	return fmt.Sprintf("NOTIFY %s SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:6060;branch=%s\r\nMax-Forwards: 70\r\nFrom: %s;tag=notifier\r\n"+
		"To: %s\r\nCall-ID: %s\r\nCSeq: %d NOTIFY\r\nContact: <sip:scscf@127.0.0.1:6060>\r\nEvent: %s\r\nSubscription-State: %s\r\n"+
		"Content-Type: application/reginfo+xml\r\nContent-Length: %d\r\n\r\n%s",
		contactURI(sub.get("Contact")), branch, withoutTag(sub.get("To")), sub.get("From"), callID, cseq, event, state, len(body), body)
}

func reginfoDoc(version int, state string, registrations ...string) string {
	return fmt.Sprintf(`<?xml version="1.0"?><reginfo xmlns="urn:ietf:params:xml:ns:reginfo" version="%d" state=%q>%s</reginfo>`,
		version, state, strings.Join(registrations, ""))
}

func registrationXML(aor, state string, contacts ...string) string {
	return fmt.Sprintf(`<registration aor=%q id="r1" state=%q>%s</registration>`, aor, state, strings.Join(contacts, ""))
}

func contactXML(uri, state, event, attrs string) string {
	return fmt.Sprintf(`<contact id="c1" state=%q event=%q%s><uri>%s</uri></contact>`, state, event, attrs, uri)
}

// regListener hears the registration and the end of calls.
type regListener struct {
	regEvents
	endMu  sync.Mutex
	ending []error
}

func (l *regListener) Ended(err error) {
	l.endMu.Lock()
	defer l.endMu.Unlock()
	l.ending = append(l.ending, err)
}

func (l *regListener) ends() []error {
	l.endMu.Lock()
	defer l.endMu.Unlock()
	return append([]error(nil), l.ending...)
}

// regRig is a phone registered for 3600 s with a subscription to its reg event.
type regRig struct {
	t               *testing.T
	p               *sipPeer
	phone           *Phone
	clock, subClock *testClock
	reg             *registrar
	n               *regNotifier
	events          *regListener
	log             *logBuffer
	sub             message // the first SUBSCRIBE
}

func newRegRig(t *testing.T, more []regStep, subSteps ...subStep) *regRig {
	t.Helper()
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, append([]regStep{challenge(testNonce(1)), registered(3600, testServiceRoute...)}, more...)...)
	n := newRegNotifier(t, p, subSteps...)
	r := &regRig{t: t, p: p, reg: reg, n: n, events: &regListener{}, log: &logBuffer{}}
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Listener = r.events
	cfg.Log = slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	r.phone, r.clock = phoneWith(t, cfg)
	r.subClock = newTestClock()
	r.phone.subWait = r.subClock.wait
	register(t, r.phone)
	r.sub = n.await(1)[0]
	return r
}

// ours is the contact of the phone, as the notifier names it.
func (r *regRig) ours() string { return contactURI(r.sub.get("Contact")) }

// notify sends a NOTIFY of the subscription with cseq and body and returns its branch.
func (r *regRig) notify(cseq int, body string) string {
	branch := fmt.Sprintf("z9hG4bKnotify%d", notifyCount.Add(1))
	r.p.send(notifyOf(r.sub, r.sub.get("Call-ID"), cseq, branch, "reg", "active;expires=600000", body))
	return branch
}

// contactEvent is a full reginfo in which the contact of the phone has state and event.
func (r *regRig) contactEvent(version int, regState, state, event, attrs string) string {
	return reginfoDoc(version, "full", registrationXML(testIMPU, regState, contactXML(r.ours(), state, event, attrs)))
}

// quiet checks that the registration stays Registered without another REGISTER.
func (r *regRig) quiet() {
	r.t.Helper()
	time.Sleep(150 * time.Millisecond)
	if got := len(r.reg.received()); got != 2 {
		r.t.Errorf("%d REGISTER, want 2: nothing was sent again", got)
	}
	if s := r.phone.Registration(); s.State != Registered || s.Err != nil {
		r.t.Errorf("registration %v %v, want Registered", s.State, s.Err)
	}
}

func asNetworkDeregistered(t *testing.T, err error) *NetworkDeregistered {
	t.Helper()
	var nd *NetworkDeregistered
	if !errors.As(err, &nd) {
		t.Fatalf("%v (%T), want a *NetworkDeregistered", err, err)
	}
	return nd
}

func TestTheRegEventIsSubscribedAfterRegister(t *testing.T) {
	r := newRegRig(t, nil)
	first, s := r.reg.received()[0], r.sub
	if s.uri != "sip:alice@ims.example" || s.get("Event") != "reg" || s.get("Accept") != "application/reginfo+xml" ||
		s.get("Expires") != "600000" || s.get("Route") != strings.Join(testServiceRoute, ", ") || s.get("CSeq") != "1 SUBSCRIBE" ||
		contactURI(s.get("Contact")) != contactURI(first.get("Contact")) || s.get("Call-ID") == first.get("Call-ID") ||
		!strings.Contains(s.get("From"), ";tag=") || strings.Contains(s.get("To"), "tag=") ||
		!strings.HasPrefix(s.get("From"), "<sip:alice@ims.example>") || s.get("To") != "<sip:alice@ims.example>" {
		t.Errorf("SUBSCRIBE %s %v, want the reg event of the default public identity over the Service-Route", s.uri, s.headers)
	}
	r.quiet()
}

func TestANonSIPDefaultIdentitySubscribesTheIMPU(t *testing.T) {
	p := newSIPPeer(t)
	newRegistrar(t, p, challenge(testNonce(1)), func(m message) (string, bool) {
		return regReply(m, "200 OK", fmt.Sprintf("Contact: %s;expires=3600", m.get("Contact")),
			"P-Associated-URI: <tel:+15551234>, <sip:alice@ims.example>"), false
	})
	n := newRegNotifier(t, p)
	phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	register(t, phone)
	if s := n.await(1)[0]; s.uri != testIMPU || s.get("To") != "<"+testIMPU+">" || s.get("Route") != "" {
		t.Errorf("SUBSCRIBE %s %v, want the IMPU without a Route", s.uri, s.headers)
	}
}

func TestANotifyThatKeepsTheContactChangesNothing(t *testing.T) {
	r := newRegRig(t, nil)
	for i, body := range []string{
		r.contactEvent(0, "active", "active", "registered", ` expires="3600"`),
		reginfoDoc(1, "partial", registrationXML(testIMPU, "active", contactXML(r.ours(), "active", "refreshed", ` expires="3600"`))),
		reginfoDoc(2, "partial", registrationXML("sip:other@ims.example", "terminated")),
		reginfoDoc(3, "full", registrationXML(testIMPU, "active", contactXML("sip:someone@10.0.0.1", "terminated", "rejected", ""),
			contactXML(r.ours(), "active", "created", ""))),
		"",
	} {
		if got := r.n.statusOf(r.notify(i+1, body)); got != 200 {
			t.Errorf("NOTIFY %d answered %d, want 200", i+1, got)
		}
	}
	r.quiet()
}

func TestADeactivatedContactRegistersAgainAndSubscribesAgain(t *testing.T) {
	r := newRegRig(t, []regStep{silent, challenge(testNonce(2)), registered(3600, testServiceRoute...)})
	if got := r.n.statusOf(r.notify(1, r.contactEvent(0, "terminated", "terminated", "deactivated", ""))); got != 200 {
		t.Fatalf("NOTIFY answered %d, want 200", got)
	}
	again := r.reg.await(3)[2]
	eventually(t, "Recovering", stateIs(r.phone, Recovering))
	if nd := asNetworkDeregistered(t, r.phone.Registration().Err); nd.Event != "deactivated" {
		t.Errorf("cause %+v, want deactivated", nd)
	}
	if d := digestParams(t, again.get("Authorization")); again.get("Expires") != "600000" || d["response"] != "" {
		t.Errorf("REGISTER %v, want an initial registration", again.headers)
	}
	r.reg.answerNow(r.p, again, regReply(again, "500 Server Internal Error"))
	r.clock.elapse(t) // the backoff of the failed registration
	eventually(t, "Registered again", stateIs(r.phone, Registered))
	if s := r.n.await(2)[1]; s.get("Call-ID") == r.sub.get("Call-ID") || strings.Contains(s.get("To"), "tag=") {
		t.Errorf("SUBSCRIBE %v after the new registration, want a new subscription", s.headers)
	}
}

func TestAContactOnProbationRegistersAgainAfterItsRetryAfter(t *testing.T) {
	r := newRegRig(t, []regStep{challenge(testNonce(2)), registered(3600)})
	r.notify(1, r.contactEvent(0, "active", "terminated", "probation", ` retry-after="120"`))
	eventually(t, "Recovering", stateIs(r.phone, Recovering))
	if nd := asNetworkDeregistered(t, r.phone.Registration().Err); nd.Event != "probation" || nd.RetryAfter != 120*time.Second {
		t.Errorf("cause %+v, want probation after 120 s", nd)
	}
	if w := r.clock.nextWait(t); w.d != 120*time.Second {
		t.Errorf("wait %v, want the retry-after of 120 s", w.d)
	} else {
		r.clock.advance(w.d)
		close(w.release)
	}
	r.reg.await(4)
	eventually(t, "Registered again", stateIs(r.phone, Registered))
}

func TestAShortenedRegistrationIsRefreshedEarlierNeverLater(t *testing.T) {
	r := newRegRig(t, nil)
	r.notify(1, r.contactEvent(0, "active", "active", "shortened", ` expires="1000"`))
	eventually(t, "the refresh brought forward", func() bool { return r.phone.untilRefresh() <= 500*time.Second })
	r.notify(2, r.contactEvent(1, "active", "active", "shortened", ` expires="2000"`))
	if got := r.n.statusOf(r.notify(3, r.contactEvent(2, "active", "active", "shortened", ` expires="1800"`))); got != 200 {
		t.Fatalf("NOTIFY answered %d", got)
	}
	if due := r.phone.untilRefresh(); due > 500*time.Second {
		t.Errorf("refresh due in %v after a later shortening, want it kept at 500 s", due)
	}
	r.quiet()
}

func TestARejectedRegistrationFailsAndEndsTheCall(t *testing.T) {
	r := newRegRig(t, nil)
	dial(t, r.phone)
	if got := r.n.statusOf(r.notify(1, r.contactEvent(0, "terminated", "terminated", "rejected", ""))); got != 200 {
		t.Fatalf("NOTIFY answered %d, want 200", got)
	}
	eventually(t, "Failed", stateIs(r.phone, Failed))
	if nd := asNetworkDeregistered(t, r.phone.Registration().Err); nd.Event != "rejected" {
		t.Errorf("cause %+v, want rejected", nd)
	}
	eventually(t, "the call ended", func() bool { return len(r.events.ends()) == 1 })
	if err := r.events.ends()[0]; asNetworkDeregistered(t, err).Event != "rejected" {
		t.Errorf("the call ended with %v", err)
	}
	r.p.await("BYE", 1)
	eventually(t, "the socket released", func() bool { return linkOf(r.phone) == nil })
	// The phone is busy until the teardown of the call has told the Listener.
	eventually(t, "Unregister after rejected", func() bool { return r.phone.Unregister(t.Context()) == nil })
	if s := r.phone.Registration().State; s != Unregistered || len(r.reg.received()) != 2 {
		t.Errorf("state %v after %d REGISTER, want Unregistered without a de-REGISTER", s, len(r.reg.received()))
	}
}

func TestARegistrationTheNetworkEndedFailsAndReleasesTheSocket(t *testing.T) {
	for _, c := range []struct{ name, regState, state, event, want string }{
		{"unregistered", "terminated", "terminated", "unregistered", "unregistered"},
		{"expired", "active", "terminated", "expired", "expired"},
		{"registration terminated", "terminated", "", "", "terminated"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRegRig(t, nil)
			port := sourceOf(r.p)
			body := r.contactEvent(0, c.regState, c.state, c.event, "")
			if c.state == "" {
				body = reginfoDoc(0, "partial", registrationXML(testIMPU, "terminated"))
			}
			if got := r.n.statusOf(r.notify(1, body)); got != 200 {
				t.Fatalf("NOTIFY answered %d, want 200", got)
			}
			eventually(t, "Failed", stateIs(r.phone, Failed))
			if nd := asNetworkDeregistered(t, r.phone.Registration().Err); nd.Event != c.want {
				t.Errorf("cause %+v, want %s", nd, c.want)
			}
			eventually(t, "the socket released", func() bool { return linkOf(r.phone) == nil })
			if conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(port)); err != nil {
				t.Errorf("the SIP port is still bound: %v", err)
			} else {
				_ = conn.Close()
			}
			eventually(t, "Failed is told", func() bool { return r.events.last().State == Failed })
			if err := r.phone.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
			if err := r.phone.Unregister(t.Context()); err != nil {
				t.Errorf("Unregister: %v", err)
			}
			if s := r.phone.Registration().State; s != Unregistered || len(r.reg.received()) != 2 {
				t.Errorf("state %v after %d REGISTER, want Unregistered without a de-REGISTER", s, len(r.reg.received()))
			}
			if err := r.phone.Unregister(t.Context()); !errors.Is(err, ErrNotRegistered) {
				t.Errorf("a second Unregister: %v", err)
			}
		})
	}
}

func TestANotifyThatCannotBeTakenIsRefused(t *testing.T) {
	r := newRegRig(t, nil)
	send := func(callID string, cseq int, event, body string) int {
		branch := fmt.Sprintf("z9hG4bKbad%d", notifyCount.Add(1))
		r.p.send(notifyOf(r.sub, callID, cseq, branch, event, "active", body))
		return r.n.statusOf(branch)
	}
	deactivated := r.contactEvent(0, "terminated", "terminated", "deactivated", "")
	if got := send("another-dialog", 1, "reg", deactivated); got != 481 {
		t.Errorf("NOTIFY of another dialog answered %d, want 481", got)
	}
	if got := send(r.sub.get("Call-ID"), 1, "presence", deactivated); got != 489 {
		t.Errorf("NOTIFY of another event answered %d, want 489", got)
	}
	if got := send(r.sub.get("Call-ID"), 2, "reg", "<reginfo><registration"); got != 400 {
		t.Errorf("NOTIFY with bad XML answered %d, want 400", got)
	}
	if got := send(r.sub.get("Call-ID"), 3, "reg", `<!DOCTYPE r [<!ENTITY x SYSTEM "file:///etc/passwd">]><reginfo state="full" version="0">&x;</reginfo>`); got != 400 {
		t.Errorf("NOTIFY with an external entity answered %d, want 400", got)
	}
	r.quiet()
}

func TestANotifyFromAnotherSourceIsIgnored(t *testing.T) {
	r := newRegRig(t, nil)
	stranger, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)})
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	defer func() { _ = stranger.Close() }()
	branch := "z9hG4bKstranger"
	text := notifyOf(r.sub, r.sub.get("Call-ID"), 1, branch, "reg", "active", r.contactEvent(0, "terminated", "terminated", "deactivated", ""))
	if _, err := stranger.WriteToUDPAddrPort([]byte(text), sourceOf(r.p)); err != nil {
		t.Fatal(err)
	}
	_ = stranger.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _, err := stranger.ReadFromUDP(make([]byte, 2048)); err == nil {
		t.Errorf("the stranger got %d bytes back", n)
	}
	r.quiet()
}

func TestNotifiesAreTakenInTheOrderOfTheirCSeq(t *testing.T) {
	r := newRegRig(t, nil)
	newer := r.notify(5, r.contactEvent(1, "active", "active", "shortened", ` expires="1000"`))
	if got := r.n.statusOf(newer); got != 200 {
		t.Fatalf("NOTIFY 5 answered %d", got)
	}
	if got := r.n.statusOf(r.notify(4, r.contactEvent(0, "terminated", "terminated", "deactivated", ""))); got != 500 {
		t.Errorf("an older NOTIFY answered %d, want 500", got)
	}
	// The same NOTIFY again, same CSeq and branch, is a repeat and not out of order.
	r.p.send(notifyOf(r.sub, r.sub.get("Call-ID"), 5, newer, "reg", "active;expires=600000", r.contactEvent(1, "active", "active", "shortened", ` expires="1000"`)))
	eventually(t, "the repeat answered", func() bool { return len(r.n.responsesTo(newer)) >= 2 })
	if got := r.n.responsesTo(newer)[1].status; got != 200 {
		t.Errorf("the repeat answered %d, want 200", got)
	}
	r.quiet()
}

func TestANotifyBeforeThe2xxOfTheSubscribeIsTaken(t *testing.T) {
	r := newRegRig(t, nil, subSilent)
	if got := r.n.statusOf(r.notify(1, r.contactEvent(0, "active", "active", "registered", ""))); got != 200 {
		t.Fatalf("NOTIFY before the 2xx answered %d, want 200", got)
	}
	r.n.answerNow(r.p, r.sub, subAccept(1000)(r.sub))
	if w := r.subClock.nextWait(t); w.d != 599400*time.Second {
		t.Errorf("subscription refreshed after %v, want 600 s before the expiry of the NOTIFY", w.d)
	}
	r.notify(2, r.contactEvent(1, "active", "active", "shortened", ` expires="1000"`))
	eventually(t, "the shortening taken", func() bool { return r.phone.untilRefresh() <= 500*time.Second })
}

func TestAFailedSubscribeNeverFailsTheRegistration(t *testing.T) {
	for _, c := range []struct {
		name  string
		step  subStep
		tries int
	}{
		{"489", subStatus("489 Bad Event"), 1},
		{"501", subStatus("501 Not Implemented"), 1},
		{"404", subStatus("404 Not Found"), 1},
		{"403", subStatus("403 Forbidden"), 1},
		{"no answer", subSilent, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRegRig(t, nil, slices.Repeat([]subStep{c.step}, maxSubscribeTries+1)...)
			for i := 1; i < c.tries; i++ {
				r.subClock.elapse(t)
				r.n.await(i + 1)
			}
			if c.tries > 1 {
				time.Sleep(1500 * time.Millisecond) // Timer F of the last one
			}
			r.subClock.noWait(t)
			if got := len(r.n.subscriptions()); got != c.tries {
				t.Errorf("%d SUBSCRIBE, want %d", got, c.tries)
			}
			if got := strings.Count(r.log.String(), `level=WARN msg="phone: no subscription to the reg event`); got != 1 {
				t.Errorf("%d warnings, want one:\n%s", got, r.log.String())
			}
			r.quiet()
		})
	}
}

func TestASubscriptionIsRefreshedBeforeItEndsAndRenewedAfter481(t *testing.T) {
	r := newRegRig(t, nil, subAccept(1000), subStatus("481 Call/Transaction Does Not Exist"))
	if w := r.subClock.elapse(t); w != 500*time.Second {
		t.Errorf("subscription refreshed after %v, want half of 1000 s", w)
	}
	got := r.n.await(3)
	refresh, renewed := got[1], got[2]
	if refresh.get("Call-ID") != r.sub.get("Call-ID") || refresh.get("CSeq") != "2 SUBSCRIBE" || !strings.Contains(refresh.get("To"), "tag=notifier") ||
		refresh.uri != "sip:scscf@127.0.0.1:6060" || refresh.get("Expires") != "600000" {
		t.Errorf("refresh %s %v, want the next SUBSCRIBE of the dialog", refresh.uri, refresh.headers)
	}
	if renewed.get("Call-ID") == r.sub.get("Call-ID") || strings.Contains(renewed.get("To"), "tag=") || renewed.uri != "sip:alice@ims.example" {
		t.Errorf("after 481: %s %v, want a new subscription", renewed.uri, renewed.headers)
	}
	r.quiet()
}

func TestUnregisterDropsTheSubscriptionWithoutSubscribe(t *testing.T) {
	r := newRegRig(t, []regStep{silent})
	done := make(chan error, 1)
	go func() { done <- r.phone.Unregister(t.Context()) }()
	dereg := r.reg.await(3)[2]
	if got := r.n.statusOf(r.notify(1, r.contactEvent(0, "terminated", "terminated", "unregistered", ""))); got != 481 {
		t.Errorf("NOTIFY of the dropped subscription answered %d, want 481", got)
	}
	r.reg.answerNow(r.p, dereg, regReply(dereg, "200 OK"))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s := r.phone.Registration(); s.State != Unregistered || s.Err != nil {
		t.Errorf("registration %v %v, want Unregistered", s.State, s.Err)
	}
	for _, s := range r.n.subscriptions() {
		if s.get("Expires") == "0" {
			t.Errorf("a SUBSCRIBE with Expires 0: %v", s.headers)
		}
	}
}

func TestCloseWhileSubscribedLeavesNothingRunning(t *testing.T) {
	p := newSIPPeer(t)
	before := runtime.NumGoroutine()
	newRegistrar(t, p, challenge(testNonce(1)), registered(3600))
	n := newRegNotifier(t, p)
	phone, err := New(subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}}))
	if err != nil {
		t.Fatal(err)
	}
	register(t, phone)
	n.await(1)
	if err := phone.Close(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the goroutines of the phone have ended", func() bool { return runtime.NumGoroutine() <= before })
	if len(n.subscriptions()) != 1 {
		t.Errorf("%d SUBSCRIBE, want only the first", len(n.subscriptions()))
	}
}

func TestReginfoIsReadWithinLimits(t *testing.T) {
	if _, err := readReginfo([]byte(reginfoDoc(0, "full") + strings.Repeat(" ", maxReginfo))); err == nil {
		t.Error("a reginfo above the limit was read")
	}
	for name, body := range map[string]string{
		"not XML":     "garbage",
		"other root":  `<presence state="full"/>`,
		"no state":    `<reginfo version="0"/>`,
		"entity":      `<!DOCTYPE r [<!ENTITY x "y">]><reginfo state="full" version="0">&x;</reginfo>`,
		"truncated":   `<reginfo state="full" version="0"><registration aor="a"`,
		"bad version": `<reginfo state="full" version="x"/>`,
	} {
		if _, err := readReginfo([]byte(body)); err == nil {
			t.Errorf("%s was read", name)
		}
	}
	ri, err := readReginfo([]byte(reginfoDoc(7, "partial", registrationXML(testIMPU, "active", contactXML("sip:tok@1.2.3.4:5", "active", "shortened", ` expires="30"`)))))
	if err != nil || ri.Version != 7 || ri.State != "partial" || len(ri.Registrations) != 1 || ri.Registrations[0].Contacts[0].Expires != "30" {
		t.Errorf("%+v %v", ri, err)
	}
	if o := ri.outcome([]string{testIMPU}, "tok"); o.kind != outcomeShortened || o.expires != 30*time.Second {
		t.Errorf("outcome %+v, want shortened to 30 s", o)
	}
}

func TestTheCauseOfANetworkDeregistrationHoldsOnlyTheEvent(t *testing.T) {
	err := error(&NetworkDeregistered{Event: "probation", RetryAfter: time.Minute})
	if got := err.Error(); got != "softphone: the network ended the registration: probation" {
		t.Errorf("%q", got)
	}
}

// notifyIn sends a NOTIFY in the dialog of the SUBSCRIBE sub with the Subscription-State state and returns its branch.
func (r *regRig) notifyIn(sub message, cseq int, state, body string) string {
	branch := fmt.Sprintf("z9hG4bKnotify%d", notifyCount.Add(1))
	r.p.send(notifyOf(sub, sub.get("Call-ID"), cseq, branch, "reg", state, body))
	return branch
}

// endSubscription ends the subscription of sub with a NOTIFY of the Subscription-State state, once the phone waits for its
// refresh.
func (r *regRig) endSubscription(sub message, state string) {
	r.t.Helper()
	r.subClock.nextWait(r.t) // the refresh of sub: its 2xx was taken; the NOTIFY cuts this wait short
	if got := r.n.statusOf(r.notifyIn(sub, 1, state, "")); got != 200 {
		r.t.Fatalf("NOTIFY %q answered %d, want 200", state, got)
	}
}

func TestASubscriptionEndedByTheNotifierIsRenewedByItsReason(t *testing.T) {
	const gives = `msg="phone: the notifier ended the subscription to the reg event`
	for _, c := range []struct {
		name, state string
		wait        time.Duration // the wait before a new subscription; 0: none
	}{
		{"rejected", "terminated;reason=rejected", 0},
		{"noresource", "terminated;reason=noresource", 0},
		{"invariant", "terminated;reason=invariant", 0},
		{"an unknown reason", "terminated;reason=whatever;retry-after=10", 0},
		{"deactivated", "terminated;reason=deactivated", 45 * time.Second},
		{"timeout", "terminated;reason=timeout", 45 * time.Second},
		{"probation without retry-after", "terminated;reason=probation", 45 * time.Second},
		{"probation", "terminated;reason=probation;retry-after=120", 120 * time.Second},
		{"giveup waits retry-after in full", "terminated;reason=giveup;retry-after=1800", 1800 * time.Second},
		{"giveup above 1800 s", "terminated;reason=giveup;retry-after=1801", 0},
		{"probation with a huge retry-after", "terminated;reason=probation;retry-after=99999999999999999999", 0},
		{"no reason", "terminated", 45 * time.Second},
		{"no reason with retry-after", "terminated;retry-after=200", 200 * time.Second},
		{"no reason with retry-after above 1800 s", "terminated;retry-after=3600", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRegRig(t, nil)
			r.endSubscription(r.sub, c.state)
			if c.wait == 0 {
				r.subClock.noWait(t)
				if got := len(r.n.subscriptions()); got != 1 {
					t.Errorf("%d SUBSCRIBE, want no new subscription", got)
				}
				if got := strings.Count(r.log.String(), gives); got != 1 {
					t.Errorf("%d logs of the end, want one:\n%s", got, r.log.String())
				}
				r.quiet()
				return
			}
			if got := len(r.n.subscriptions()); got != 1 {
				t.Errorf("%d SUBSCRIBE before the wait, want none new", got)
			}
			if got := r.subClock.elapse(t); got != c.wait {
				t.Errorf("subscribed again after %v, want %v", got, c.wait)
			}
			if s := r.n.await(2)[1]; s.get("Call-ID") == r.sub.get("Call-ID") || strings.Contains(s.get("To"), "tag=") {
				t.Errorf("SUBSCRIBE %v, want a new subscription", s.headers)
			}
			r.quiet()
		})
	}
}

func TestSubscriptionsEndedInARowAreRenewedAtMostThreeTimes(t *testing.T) {
	for _, c := range []struct {
		name  string
		state string
	}{
		{"no reason", "terminated"},
		{"deactivated", "terminated;reason=deactivated"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRegRig(t, nil)
			sub := r.sub
			for i := range maxResubscribes {
				r.endSubscription(sub, c.state)
				if got, want := r.subClock.elapse(t), r.phone.backoff(i+1, 0); got != want {
					t.Errorf("cycle %d waited %v, want %v", i+1, got, want)
				}
				sub = r.n.await(i + 2)[i+1] // a 2xx alone does not reset the count
			}
			r.endSubscription(sub, c.state)
			r.subClock.noWait(t)
			if got := len(r.n.subscriptions()); got != maxResubscribes+1 {
				t.Errorf("%d SUBSCRIBE, want %d", got, maxResubscribes+1)
			}
			r.quiet()
		})
	}
}

func TestASubscriptionThatStayedUpAMinuteResetsTheCount(t *testing.T) {
	r := newRegRig(t, nil)
	sub := r.sub
	for i := range maxResubscribes + 1 {
		r.subClock.nextWait(t) // the refresh of sub: its 2xx was taken
		want := r.phone.backoff(i+1, 0)
		if i == maxResubscribes {
			r.clock.advanceMono(resubscribeReset) // this one stayed up a minute
			want = r.phone.backoff(1, 0)
		}
		if got := r.n.statusOf(r.notifyIn(sub, 1, "terminated", "")); got != 200 {
			t.Fatalf("NOTIFY answered %d", got)
		}
		if got := r.subClock.elapse(t); got != want {
			t.Errorf("cycle %d waited %v, want %v", i+1, got, want)
		}
		sub = r.n.await(i + 2)[i+1]
	}
	r.quiet()
}

func TestARegistrationAgainSubscribesAgainAfterTheNotifierRefused(t *testing.T) {
	r := newRegRig(t, []regStep{challenge(testNonce(2)), registered(3600, testServiceRoute...)})
	r.endSubscription(r.sub, "terminated;reason=rejected")
	r.subClock.noWait(t)
	if got := len(r.n.subscriptions()); got != 1 {
		t.Fatalf("%d SUBSCRIBE after rejected, want 1", got)
	}
	if got := r.n.statusOf(r.notifyIn(r.sub, 2, "active", r.contactEvent(0, "terminated", "terminated", "deactivated", ""))); got != 200 {
		t.Fatalf("NOTIFY answered %d, want 200", got)
	}
	r.reg.await(4)
	eventually(t, "Registered again", stateIs(r.phone, Registered))
	if s := r.n.await(2)[1]; s.get("Call-ID") == r.sub.get("Call-ID") || strings.Contains(s.get("To"), "tag=") {
		t.Errorf("SUBSCRIBE %v after the new registration, want a new subscription", s.headers)
	}
}

func TestANotifyOfAnotherContentTypeIsRefused(t *testing.T) {
	r := newRegRig(t, nil)
	branch := fmt.Sprintf("z9hG4bKtype%d", notifyCount.Add(1))
	text := notifyOf(r.sub, r.sub.get("Call-ID"), 1, branch, "reg", "active", r.contactEvent(0, "terminated", "terminated", "deactivated", ""))
	r.p.send(strings.Replace(text, "Content-Type: application/reginfo+xml", "Content-Type: application/pidf+xml", 1))
	if got := r.n.statusOf(branch); got != 415 {
		t.Errorf("NOTIFY of application/pidf+xml answered %d, want 415", got)
	}
	r.quiet()
}

func TestOnlyANewerReginfoVersionCounts(t *testing.T) {
	r := newRegRig(t, nil)
	if got := r.n.statusOf(r.notify(1, r.contactEvent(5, "active", "active", "shortened", ` expires="2000"`))); got != 200 {
		t.Fatalf("NOTIFY answered %d", got)
	}
	eventually(t, "version 5 taken", func() bool { return r.phone.untilRefresh() <= 1400*time.Second })
	for i, version := range []int{5, 4} { // equal, then older: nothing changes
		if got := r.n.statusOf(r.notify(2+i, r.contactEvent(version, "terminated", "terminated", "deactivated", ""))); got != 200 {
			t.Errorf("NOTIFY of version %d answered %d, want 200", version, got)
		}
	}
	r.quiet()
	r.notify(4, r.contactEvent(6, "active", "active", "shortened", ` expires="400"`))
	eventually(t, "version 6 taken", func() bool { return r.phone.untilRefresh() <= 200*time.Second })
}

func TestAFailedSubscriptionRefreshKeepsTheDialogUntilItsExpiry(t *testing.T) {
	for _, c := range []struct {
		name    string
		elapsed time.Duration // on the clock of the phone during the backoff
		newOne  bool
	}{
		{"before the expiry", 0, false},
		{"expired during the backoff", 1000 * time.Second, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRegRig(t, nil, subAccept(1000), subStatus("500 Server Internal Error"))
			r.subClock.elapse(t) // the refresh at half of 1000 s
			r.n.await(2)
			w := r.subClock.nextWait(t) // the backoff after the 500
			r.clock.advanceMono(c.elapsed)
			close(w.release)
			retry := r.n.await(3)[2]
			if got := retry.get("Call-ID") != r.sub.get("Call-ID"); got != c.newOne {
				t.Errorf("SUBSCRIBE %v: new dialog %v, want %v", retry.headers, got, c.newOne)
			}
			if !c.newOne && retry.get("CSeq") != "3 SUBSCRIBE" {
				t.Errorf("CSeq %q, want the next of the dialog", retry.get("CSeq"))
			}
			r.quiet()
		})
	}
}

func TestAShortenedBindingDuringTheBackoffKeepsTheBackoff(t *testing.T) {
	r := newRegRig(t, []regStep{silent, challenge(testNonce(2)), registered(3600, testServiceRoute...)})
	r.notify(1, r.contactEvent(0, "terminated", "terminated", "deactivated", ""))
	again := r.reg.await(3)[2]
	r.reg.answerNow(r.p, again, regReply(again, "500 Server Internal Error"))
	backoff := r.clock.nextWait(t)
	if got := r.n.statusOf(r.notify(2, r.contactEvent(1, "active", "active", "shortened", ` expires="1000"`))); got != 200 {
		t.Fatalf("NOTIFY answered %d", got)
	}
	w := r.clock.nextWait(t)
	if got := len(r.reg.received()); got != 3 {
		t.Errorf("%d REGISTER during the backoff, want none new", got)
	}
	if w.d != backoff.d {
		t.Errorf("waits %v after the shortening, want the rest of the backoff of %v", w.d, backoff.d)
	}
	r.clock.advance(w.d)
	close(w.release)
	eventually(t, "Registered again", stateIs(r.phone, Registered))
}

func TestANotifyThatEndsOrRenewsTheRegistrationEndsTheBackoff(t *testing.T) {
	for _, c := range []struct{ event, regState string }{{"deactivated", "terminated"}, {"rejected", "terminated"}} {
		t.Run(c.event, func(t *testing.T) {
			r := newRegRig(t, []regStep{silent, challenge(testNonce(2)), registered(3600, testServiceRoute...)})
			r.notify(1, r.contactEvent(0, "terminated", "terminated", "deactivated", ""))
			again := r.reg.await(3)[2]
			r.reg.answerNow(r.p, again, regReply(again, "500 Server Internal Error"))
			r.clock.nextWait(t) // the backoff, never released
			r.notify(2, r.contactEvent(1, c.regState, "terminated", c.event, ""))
			if c.event == "rejected" {
				eventually(t, "Failed", stateIs(r.phone, Failed))
				return
			}
			r.reg.await(4)
			eventually(t, "Registered again", stateIs(r.phone, Registered))
		})
	}
}

func FuzzReadReginfo(f *testing.F) {
	f.Add([]byte(reginfoDoc(0, "full", registrationXML(testIMPU, "terminated", contactXML("sip:tok@1.2.3.4:5", "terminated", "rejected", "")))))
	f.Add([]byte(reginfoDoc(1, "partial", registrationXML(testIMPU, "active", contactXML("sip:tok@1.2.3.4:5", "terminated", "probation", ` retry-after="99999999999999999999"`)))))
	f.Add([]byte(`<!DOCTYPE r [<!ENTITY a "aaaaaaaa"><!ENTITY b "&a;&a;&a;">]><reginfo state="full" version="0">&b;</reginfo>`))
	f.Add([]byte("<reginfo"))
	f.Fuzz(func(t *testing.T, data []byte) {
		ri, err := readReginfo(data)
		if err != nil {
			return
		}
		o := ri.outcome([]string{testIMPU}, "tok")
		if o.expires < 0 || o.retryAfter < 0 || o.retryAfter > maxBackoff {
			t.Errorf("outcome %+v out of range", o)
		}
	})
}
