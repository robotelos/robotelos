// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The STUN of the tests is written here apart from the phone's codec (RFC 5389 6 and 15.2).
const (
	testCookie         = 0x2112A442
	testBindingRequest = 0x0001
	testBindingSuccess = 0x0101
	testBindingError   = 0x0111
)

// testIsStun reports whether b looks like STUN: the first two bits zero, a whole header and the magic cookie.
func testIsStun(b []byte) bool {
	return len(b) >= 20 && b[0] < 2 && binary.BigEndian.Uint32(b[4:8]) == testCookie
}

// bindingReply is a Binding response of class to the transaction tid, with an XOR-MAPPED-ADDRESS of mapped when it is valid.
func bindingReply(class uint16, tid []byte, mapped netip.AddrPort) []byte {
	b := make([]byte, 20, 32)
	binary.BigEndian.PutUint16(b[0:], class)
	binary.BigEndian.PutUint32(b[4:], testCookie)
	copy(b[8:20], tid)
	if mapped.IsValid() {
		attr := make([]byte, 12)
		binary.BigEndian.PutUint16(attr[0:], 0x0020)
		binary.BigEndian.PutUint16(attr[2:], 8)
		attr[5] = 1
		binary.BigEndian.PutUint16(attr[6:], mapped.Port()^0x2112)
		ip := mapped.Addr().As4()
		binary.BigEndian.PutUint32(attr[8:], binary.BigEndian.Uint32(ip[:])^testCookie)
		b = append(b, attr...)
	}
	binary.BigEndian.PutUint16(b[2:], uint16(len(b)-20)) //nolint:gosec // at most 12
	return b
}

func (p *sipPeer) stunDatagrams() []stunDatagram {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.stuns)
}

func (p *sipPeer) awaitStun(n int) []stunDatagram {
	p.t.Helper()
	eventually(p.t, fmt.Sprintf("%d STUN requests", n), func() bool { return len(p.stunDatagrams()) >= n })
	return p.stunDatagrams()
}

func (p *sipPeer) onStun(f func(p *sipPeer, req []byte, from netip.AddrPort)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stun = f
}

func (p *sipPeer) onOptions(f func(p *sipPeer, m message)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.options = f
}

// sentPort is the port of the sent-by of the Via of m.
func sentPort(m message) int {
	sentBy, _, _ := strings.Cut(m.get("Via"), ";")
	_, port, _ := strings.Cut(sentBy[strings.LastIndex(sentBy, " ")+1:], ":")
	n, _ := strconv.Atoi(port)
	return n
}

// withVia returns m with keep=value in its Via when keep is not empty, and received and rport: none when rport is 0, the port
// of the sent-by when -1.
func withVia(m message, keep string, rport int) message {
	m.headers = slices.Clone(m.headers)
	for i, h := range m.headers {
		if h.name != "Via" {
			continue
		}
		v := h.value
		if keep != "" {
			v = strings.Replace(v, ";keep", ";keep="+keep, 1)
		}
		if rport == -1 {
			rport = sentPort(m)
		}
		if rport > 0 {
			v = strings.Replace(v, ";rport", fmt.Sprintf(";received=127.0.0.1;rport=%d", rport), 1)
		}
		m.headers[i].value = v
		break
	}
	return m
}

// keptRegistered answers with the 200 of a registration granted for expires seconds whose Via says keep, with received and rport
// of the sent-by (withVia).
func keptRegistered(expires int, keep string) regStep {
	return func(m message) (string, bool) { return registered(expires)(withVia(m, keep, -1)) }
}

func hasBareKeep(via string) bool {
	return slices.ContainsFunc(strings.Split(via, ";"), func(p string) bool { return strings.TrimSpace(p) == "keep" })
}

// keepRig is a registered phone with a subscription to its reg event that answers, and a clock of its own for the keep-alive.
type keepRig struct {
	t                *testing.T
	p                *sipPeer
	phone            *Phone
	clock, keepClock *testClock
	reg              *registrar
	events           *regEvents
	log              *logBuffer
	local            netip.AddrPort // the SIP socket of the phone

	mu sync.Mutex
	at []Registration // the registration of the phone when each REGISTER arrived, from the second on
}

func newKeepRig(t *testing.T, random float64, options time.Duration, steps ...regStep) *keepRig {
	t.Helper()
	return newKeepRigWith(t, random, options, func(*Config) {}, steps...)
}

// newKeepRigWith is newKeepRig with tweak applied to the Config before New.
func newKeepRigWith(t *testing.T, random float64, options time.Duration, tweak func(*Config), steps ...regStep) *keepRig {
	t.Helper()
	p := newSIPPeer(t)
	r := &keepRig{t: t, p: p, events: &regEvents{}, log: &logBuffer{}, keepClock: newTestClock()}
	var phone *Phone
	for i, step := range steps {
		steps[i] = func(m message) (string, bool) {
			r.mu.Lock()
			if phone != nil {
				r.at = append(r.at, phone.Registration())
			}
			r.mu.Unlock()
			return step(m)
		}
	}
	r.reg = newRegistrar(t, p, steps...)
	newRegNotifier(t, p, subAccept(600000))
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Listener, cfg.OptionsKeepAlive = r.events, options
	cfg.Log = slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	tweak(&cfg)
	r.phone, r.clock = phoneWith(t, cfg)
	r.mu.Lock()
	phone = r.phone
	r.mu.Unlock()
	r.phone.subWait = newTestClock().wait
	r.phone.keepWait, r.phone.keepRandom = r.keepClock.wait, func() float64 { return random }
	register(t, r.phone)
	r.local = linkOf(r.phone).local
	return r
}

// toPhone sends b from the proxy to the SIP socket of the phone.
func (r *keepRig) toPhone(b []byte) {
	if _, err := r.p.sip.WriteToUDPAddrPort(b, r.local); err != nil {
		r.t.Fatal(err)
	}
}

// interval returns the next wait of the keep-alive that is not the limit of a probe, unreleased.
func (r *keepRig) interval() clockWait {
	r.t.Helper()
	for {
		if w := r.keepClock.nextWait(r.t); w.d != optionsLimit {
			return w
		}
	}
}

// flowFailedSeen reports whether a REGISTER went out while the phone was Recovering with a *FlowError.
func (r *keepRig) flowFailedSeen() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.at, func(s Registration) bool {
		var fe *FlowError
		return s.State == Recovering && errors.As(s.Err, &fe)
	})
}

func (r *keepRig) recovered() {
	r.t.Helper()
	r.reg.await(4)
	eventually(r.t, "Registered again", func() bool { s := r.phone.Registration(); return s.State == Registered && s.Err == nil })
	if !r.flowFailedSeen() {
		r.t.Error("no REGISTER went out while Recovering with a *FlowError")
	}
}

func TestEveryRegisterOffersKeepWithoutAValue(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), registered(60), challenge(testNonce(2)), registered(120))
	r.clock.elapse(t) // the refresh
	r.reg.await(4)
	r.clock.nextWait(t) // the refresh has its outcome
	if err := r.phone.Close(); err != nil {
		t.Fatal(err)
	}
	got := r.reg.received()
	if len(got) != 5 {
		t.Fatalf("%d REGISTER, want 5", len(got))
	}
	for _, m := range got {
		if !hasBareKeep(m.get("Via")) {
			t.Errorf("REGISTER %s with Via %q, want a keep without a value (RFC 6223 4.2.1)", m.get("CSeq"), m.get("Via"))
		}
	}
}

func TestNoStunGoesOutWithoutANegotiatedValue(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(3600, ""))
	r.keepClock.noWait(t)
	r.clock.nextWait(t)
	if n := len(r.p.stunDatagrams()); n != 0 {
		t.Errorf("%d STUN requests, want none without a keep value (RFC 5626 8)", n)
	}
}

func TestTheStunIntervalIsBetween80And100PercentOfKeep(t *testing.T) {
	for _, c := range []struct {
		keep          string
		random        float64
		least, most   time.Duration
		requestsAfter bool
	}{
		{"30", 0, 24 * time.Second, 24 * time.Second, true},
		{"30", 0.5, 27 * time.Second, 27 * time.Second, false},
		{"30", 0.999999, 29900 * time.Millisecond, 30 * time.Second, false},
		{"0", 0, 24 * time.Second, 24 * time.Second, false}, // keep=0: the default of a UDP flow, 24 to 29 s
		{"0", 0.999999, 28900 * time.Millisecond, 29 * time.Second, false},
	} {
		t.Run(fmt.Sprintf("keep=%s random %v", c.keep, c.random), func(t *testing.T) {
			r := newKeepRig(t, c.random, 0, challenge(testNonce(1)), keptRegistered(3600, c.keep))
			w := r.keepClock.nextWait(t)
			if w.d < c.least || w.d > c.most {
				t.Fatalf("the keep-alive waits %v, want %v to %v", w.d, c.least, c.most)
			}
			if !c.requestsAfter {
				return
			}
			r.keepClock.advance(w.d)
			close(w.release)
			d := r.p.awaitStun(1)[0]
			if d.from != r.local || len(d.data) != 20 || binary.BigEndian.Uint16(d.data[0:]) != testBindingRequest ||
				binary.BigEndian.Uint16(d.data[2:]) != 0 {
				t.Errorf("STUN %x from %v, want a Binding request without attributes from the SIP socket %v", d.data, d.from, r.local)
			}
		})
	}
}

func TestEveryRefreshNegotiatesTheKeepAliveAgain(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(60, "30"),
		challenge(testNonce(2)), keptRegistered(60, "20"), challenge(testNonce(3)), keptRegistered(60, ""))
	if w := r.keepClock.nextWait(t); w.d != 27*time.Second {
		t.Fatalf("first interval %v, want 27 s", w.d)
	}
	r.clock.elapse(t)
	r.reg.await(4)
	if w := r.keepClock.nextWait(t); w.d != 18*time.Second {
		t.Fatalf("interval after the refresh %v, want 18 s of keep=20", w.d)
	}
	r.clock.elapse(t)
	r.reg.await(6)
	r.clock.nextWait(t)
	r.keepClock.noWait(t) // the last 200 had no value: the STUN keep-alive stops (RFC 6223 4.2.2)
	if n := len(r.p.stunDatagrams()); n != 0 {
		t.Errorf("%d STUN requests, want none", n)
	}
}

func TestOnlyTheReplyToTheOutstandingRequestFromTheProxyCounts(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(3600, "30"))
	r.keepClock.elapse(t)
	req := r.p.awaitStun(1)[0].data
	if w := r.keepClock.nextWait(t); w.d != 500*time.Millisecond { // the first retransmission timer, unreleased
		t.Fatalf("wait %v, want the RTO of 500 ms", w.d)
	}
	other := loopback(t)
	tid := req[8:20]
	_, _ = other.WriteToUDPAddrPort(bindingReply(testBindingSuccess, tid, r.local), r.local)                       // not from the proxy
	r.toPhone(bindingReply(testBindingSuccess, bytes.Repeat([]byte{7}, 12), netip.MustParseAddrPort("1.2.3.4:5"))) // another transaction
	r.keepClock.noWait(t)                                                                                          // still waiting for its reply
	r.toPhone(bindingReply(testBindingSuccess, tid, r.local))
	if w := r.interval(); w.d != 27*time.Second {
		t.Errorf("wait %v after the reply, want the next interval of 27 s", w.d)
	}
	if n := len(r.reg.received()); n != 2 {
		t.Errorf("%d REGISTER, want 2: the mapping is unchanged", n)
	}
}

func TestAChangedMappedAddressRegistersAgain(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(3600, "30"), challenge(testNonce(2)), keptRegistered(7200, "30"))
	r.p.onStun(func(p *sipPeer, req []byte, from netip.AddrPort) {
		_, _ = p.sip.WriteToUDPAddrPort(bindingReply(testBindingSuccess, req[8:20], netip.AddrPortFrom(from.Addr(), from.Port()+1)), from)
	})
	r.keepClock.elapse(t)
	r.recovered()
	if text := r.log.String(); strings.Contains(text, testRES) || strings.Contains(text, "nonce=") {
		t.Errorf("the log holds a secret: %s", text)
	}
}

func TestALostStunFlowRegistersAgainAfterTheRetransmissionsOfRFC5389(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(3600, "30"), challenge(testNonce(2)), keptRegistered(7200, "30"))
	r.keepClock.elapse(t)
	var waits []time.Duration
	for range 7 {
		waits = append(waits, r.keepClock.elapse(t))
	}
	want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 8 * time.Second}
	if !slices.Equal(waits, want) {
		t.Errorf("waits %v, want %v", waits, want)
	}
	sent := r.p.awaitStun(7)
	for _, d := range sent {
		if !bytes.Equal(d.data, sent[0].data) {
			t.Errorf("request %x, want the same transaction %x each time", d.data, sent[0].data)
		}
	}
	r.recovered()
	if len(r.p.stunDatagrams()) != 7 {
		t.Errorf("%d STUN requests, want 7", len(r.p.stunDatagrams()))
	}
}

func TestAStunErrorResponseRegistersAgain(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(3600, "30"), challenge(testNonce(2)), keptRegistered(7200, "30"))
	r.p.onStun(func(p *sipPeer, req []byte, from netip.AddrPort) {
		_, _ = p.sip.WriteToUDPAddrPort(bindingReply(testBindingError, req[8:20], netip.AddrPort{}), from)
	})
	r.keepClock.elapse(t)
	r.recovered()
}

func TestTheKeepAliveStopsBeforeARegisterAndNeverEndsABackoff(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(60, "30"), status("500 Server Internal Error"),
		challenge(testNonce(2)), keptRegistered(120, "30"))
	r.keepClock.nextWait(t) // the keep-alive waits; the refresh comes first
	r.clock.elapse(t)
	r.reg.await(3)
	backoff := r.clock.nextWait(t)
	r.keepClock.noWait(t) // Recovering: no keep-alive
	r.toPhone(bindingReply(testBindingSuccess, bytes.Repeat([]byte{1}, 12), netip.MustParseAddrPort("1.2.3.4:5")))
	r.sentinel() // the read loop has handled the STUN
	if n := len(r.reg.received()); n != 3 || r.phone.Registration().State != Recovering {
		t.Fatalf("%d REGISTER in state %v, want the backoff to go on", n, r.phone.Registration().State)
	}
	r.clock.advance(backoff.d)
	close(backoff.release)
	r.reg.await(5)
	if w := r.keepClock.nextWait(t); w.d != 27*time.Second {
		t.Errorf("interval %v after the registration, want 27 s", w.d)
	}
}

func TestStoppingTheKeepAliveClearsItsQueuedFlowEvent(t *testing.T) {
	w := newRegWatch("u")
	w.flowFailed("lost")
	var k *keeper
	k.stop(w)
	if o, _ := w.takeOutcome(); o.kind != outcomeNone {
		t.Errorf("outcome %v after stop, want none", o)
	}
	select {
	case <-w.wake:
		t.Error("the wake still signals")
	default:
	}
	w.mu.Lock()
	w.pending = regOutcome{kind: outcomeDeactivated, event: "deactivated"}
	w.mu.Unlock()
	w.flowFailed("lost")
	k.stop(w)
	if o, _ := w.takeOutcome(); o.kind != outcomeDeactivated {
		t.Errorf("outcome %v, want the deactivation kept", o)
	}
}

func TestAFlowFailureRanksBelowWhatTheNetworkSaid(t *testing.T) {
	flow := regOutcome{kind: outcomeFlow, event: "lost"}
	for _, k := range []outcomeKind{outcomeProbation, outcomeDeactivated, outcomeEnded, outcomeRejected} {
		if got := flow.worse(regOutcome{kind: k}); got.kind != k {
			t.Errorf("flow then %v gives %v", k, got.kind)
		}
		if got := (regOutcome{kind: k}).worse(flow); got.kind != k {
			t.Errorf("%v then flow gives %v", k, got.kind)
		}
	}
	if got := (regOutcome{kind: outcomeShortened}).worse(flow); got.kind != outcomeFlow {
		t.Errorf("shortened then flow gives %v", got.kind)
	}
}

// answerOptions answers an OPTIONS with 200, its Via with received and rport (rport -1: the sent-by port).
func answerOptions(rport int) func(p *sipPeer, m message) {
	return func(p *sipPeer, m message) { p.send(regReply(withVia(m, "", rport), "200 OK")) }
}

func TestTheOptionsProbeGoesOutAtItsInterval(t *testing.T) {
	r := newKeepRig(t, 0.5, DefaultOptionsKeepAlive, challenge(testNonce(1)), keptRegistered(3600, ""))
	r.p.onOptions(answerOptions(-1))
	for i := range 3 {
		w := r.interval()
		if w.d != 22500*time.Millisecond {
			t.Fatalf("interval %v, want 22.5 s (90 %% of 25 s)", w.d)
		}
		r.keepClock.advance(w.d)
		close(w.release)
		r.p.await("OPTIONS", i+1)
	}
	m := r.p.received("OPTIONS")[0]
	if m.uri != "sip:"+r.p.sip.LocalAddr().String() || !strings.HasSuffix(m.get("CSeq"), " OPTIONS") || !strings.Contains(m.get("Via"), ";rport") ||
		sentPort(m) != int(r.local.Port()) || m.get("Max-Forwards") == "" {
		t.Errorf("OPTIONS %s %v", m.uri, m.headers)
	}
	if n := len(r.reg.received()); n != 2 || len(r.p.stunDatagrams()) != 0 {
		t.Errorf("%d REGISTER and %d STUN, want 2 and none", n, len(r.p.stunDatagrams()))
	}
}

func TestAMappingChangedInTheViaOfTheOptionsAnswerRegistersAgain(t *testing.T) {
	r := newKeepRig(t, 0.5, DefaultOptionsKeepAlive, challenge(testNonce(1)), keptRegistered(3600, ""),
		challenge(testNonce(2)), keptRegistered(7200, ""))
	r.p.onOptions(func(p *sipPeer, m message) { answerOptions(sentPort(m)+1)(p, m) })
	r.keepClock.elapse(t)
	r.recovered()
}

func TestThreeLostOptionsProbesRegisterAgain(t *testing.T) {
	r := newKeepRig(t, 0.5, DefaultOptionsKeepAlive, challenge(testNonce(1)), keptRegistered(3600, ""),
		challenge(testNonce(2)), keptRegistered(7200, ""))
	for i := range 3 {
		w := r.keepClock.nextWait(t) // the interval
		if n := len(r.reg.received()); n != 2 || r.phone.Registration().State != Registered {
			t.Fatalf("after %d lost probes %d REGISTER, want still 2", i, n)
		}
		r.keepClock.advance(w.d)
		close(w.release)
		r.p.await("OPTIONS", i+1)
		if d := r.keepClock.elapse(t); d != optionsLimit {
			t.Fatalf("probe %d waits %v, want its limit %v", i+1, d, optionsLimit)
		}
	}
	r.recovered()
}

func TestALateOptionsAnswerCountsAsLostAndCloseLeavesNothing(t *testing.T) {
	before := runtime.NumGoroutine()
	r := newKeepRig(t, 0.5, DefaultOptionsKeepAlive, challenge(testNonce(1)), keptRegistered(3600, ""))
	r.keepClock.elapse(t)
	m := r.p.await("OPTIONS", 1)[0]
	r.keepClock.elapse(t) // the limit passes
	r.p.send(regReply(withVia(m, "", -1), "200 OK"))
	w := r.keepClock.nextWait(t)
	if w.d != 22500*time.Millisecond || len(r.reg.received()) != 2 {
		t.Errorf("wait %v with %d REGISTER, want the next interval and no REGISTER", w.d, len(r.reg.received()))
	}
	if err := r.phone.Close(); err != nil {
		t.Fatal(err)
	}
	r.p.send(regReply(withVia(m, "", -1), "200 OK")) // after Close
	r.keepClock.noWait(t)
	eventually(t, "the goroutines of the phone have ended", func() bool { return runtime.NumGoroutine() <= before+1 }) // the peer's
}

func TestCloseAndUnregisterStopTheStunKeepAlive(t *testing.T) {
	for _, end := range []string{"Close", "Unregister"} {
		t.Run(end, func(t *testing.T) {
			r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(3600, "30"))
			r.keepClock.elapse(t)
			r.p.awaitStun(1)
			r.keepClock.nextWait(t) // a probe in flight
			var err error
			if end == "Close" {
				err = r.phone.Close()
			} else {
				err = r.phone.Unregister(t.Context())
			}
			if err != nil {
				t.Fatal(err)
			}
			r.keepClock.noWait(t)
			if n := len(r.p.stunDatagrams()); n != 1 {
				t.Errorf("%d STUN requests, want only the one before %s", n, end)
			}
		})
	}
}

func TestStunIsSwallowedAndNeverLogged(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), registered(3600))
	r.subscribed()
	before := r.log.String()
	r.toPhone(bindingReply(testBindingSuccess, bytes.Repeat([]byte{9}, 12), r.local))
	r.toPhone(append(bindingReply(testBindingRequest, bytes.Repeat([]byte{8}, 12), netip.AddrPort{}), "garbage"...))
	if lines := r.logSince(before, r.sentinel()); len(lines) != 0 {
		t.Errorf("STUN reached the log: %q", lines)
	}
	if s := r.phone.Registration(); s.State != Registered {
		t.Errorf("state %v, want Registered", s.State)
	}
}

func TestNewChecksTheOptionsKeepAlive(t *testing.T) {
	p := newSIPPeer(t)
	cfg := subscriberConfig(p, &fakeAKA{})
	cfg.OptionsKeepAlive = -time.Second
	if _, err := New(cfg); err == nil {
		t.Error("a negative OptionsKeepAlive was taken")
	}
	cfg.Subscriber, cfg.OptionsKeepAlive, cfg.Route = nil, time.Second, testRoute
	cfg.Identity = testIMPU
	if _, err := New(cfg); err == nil {
		t.Error("an OptionsKeepAlive without a Subscriber was taken")
	}
}

func TestTheOptionsProbeIsAddressedToTheProxyByDefault(t *testing.T) {
	r := newKeepRig(t, 0.5, DefaultOptionsKeepAlive, challenge(testNonce(1)), keptRegistered(3600, ""))
	r.p.onOptions(answerOptions(-1))
	r.keepClock.elapse(t)
	m := r.p.await("OPTIONS", 1)[0]
	proxy := "sip:" + r.p.sip.LocalAddr().String()
	if m.uri != proxy || m.get("To") != "<"+proxy+">" {
		t.Errorf("OPTIONS %s with To %q, want both %s", m.uri, m.get("To"), proxy)
	}
}

// testTarget is a host that resolves nowhere (RFC 6761 6.4): a probe reaches the proxy only because it is sent there.
const testTarget = "pcscf.ims.invalid:5060"

func withTarget(target string) func(*Config) {
	return func(cfg *Config) { cfg.OptionsKeepAliveTarget = target }
}

func TestTheOptionsKeepAliveTargetSetsRequestURIAndTo(t *testing.T) {
	for _, target := range []string{testTarget, "pcscf.ims.invalid", "192.0.2.7:5070"} {
		t.Run(target, func(t *testing.T) {
			r := newKeepRigWith(t, 0.5, DefaultOptionsKeepAlive, withTarget(target), challenge(testNonce(1)), keptRegistered(3600, ""))
			r.p.onOptions(answerOptions(-1))
			r.keepClock.elapse(t)
			m := r.p.await("OPTIONS", 1)[0] // it arrived at the socket of the proxy
			if m.uri != "sip:"+target || m.get("To") != "<sip:"+target+">" {
				t.Errorf("OPTIONS %s with To %q, want both sip:%s", m.uri, m.get("To"), target)
			}
			if sentPort(m) != int(r.local.Port()) {
				t.Errorf("Via %q is not the SIP socket of the phone", m.get("Via"))
			}
		})
	}
}

func TestAProbeAnsweredForTheTargetKeepsRegistered(t *testing.T) {
	r := newKeepRigWith(t, 0.5, DefaultOptionsKeepAlive, withTarget(testTarget), challenge(testNonce(1)), keptRegistered(3600, ""),
		challenge(testNonce(2)), keptRegistered(7200, ""))
	r.p.onOptions(func(p *sipPeer, m message) { // a P-CSCF that answers only what is addressed to itself
		if m.uri == "sip:"+testTarget {
			answerOptions(-1)(p, m)
		}
	})
	for i := range maxOptionsLost + 2 {
		w := r.interval()
		r.keepClock.advance(w.d)
		close(w.release)
		r.p.await("OPTIONS", i+1)
	}
	r.interval() // the keep-alive waits for the next probe: the last one passed
	if s := r.phone.Registration(); s.State != Registered || s.Err != nil || len(r.reg.received()) != 2 || r.flowFailedSeen() {
		t.Errorf("state %v (%v) after %d REGISTER, want still Registered after 2", s.State, s.Err, len(r.reg.received()))
	}
}

func TestNewChecksTheOptionsKeepAliveTarget(t *testing.T) {
	p := newSIPPeer(t)
	cfg := subscriberConfig(p, &fakeAKA{})
	cfg.OptionsKeepAliveTarget = testTarget
	if _, err := New(cfg); err == nil {
		t.Error("an OptionsKeepAliveTarget without OptionsKeepAlive was taken")
	}
	cfg.OptionsKeepAlive = DefaultOptionsKeepAlive
	good := []string{
		"pcscf.ims.example", "pcscf.ims.example:5060", "PCSCF-1.Ims.Example.", "a", "10.0.0.1", "10.0.0.1:1", "10.0.0.1:65535",
		"x1:5060", "1-2.example",
	}
	for _, good := range good {
		cfg.OptionsKeepAliveTarget = good
		if _, err := New(cfg); err != nil {
			t.Errorf("%q was refused: %v", good, err)
		}
	}
	for _, bad := range []string{
		":5060", "host:", "host:0", "host:65536", "host:99999999999", "host:+5060", "host:50a", "host:5060:5060",
		"999.1.1.1", "010.0.0.1:5060", "-host", "host-", "a.-b", "a-.b", "a..b", ".host", "::1", "[::1]", "[::1]:5060", "fe80::1%eth0",
		"host,evil", `"host"`, "host name", "host\r\nVia: x", "host\n", "<host>", "host;lr", "host?x=y", "user@host",
		"sip:host", "sips://host", "höst", "host/path", "host\x00", strings.Repeat("a", 64) + ".example", strings.Repeat("a.", 127) + "a",
	} {
		cfg.OptionsKeepAliveTarget = bad
		_, err := New(cfg)
		if err == nil {
			t.Errorf("%q was taken", bad)
			continue
		}
		if strings.ContainsAny(err.Error(), "\r\n") {
			t.Errorf("the error of %q holds a line break: %q", bad, err)
		}
	}
}

func TestTheFlowErrorHoldsOnlyItsReason(t *testing.T) {
	err := error(&FlowError{Reason: "no answer to the keep-alive"})
	if err.Error() != "softphone: the flow to the proxy failed: no answer to the keep-alive" {
		t.Errorf("text %q", err.Error())
	}
}

// The Binding response of RFC 5769 2.2: XOR-MAPPED-ADDRESS 192.0.2.1 port 32853, with SOFTWARE, MESSAGE-INTEGRITY and FINGERPRINT.
const rfc5769Response = "0101003c2112a442b7e7a701bc34d686fa87dfae" +
	"8022000b7465737420766563746f7220" +
	"002000080001a147e112a643" +
	"000800142b91f599fd9e90c38c7489f92af9ba53f06be7d7" +
	"80280004c07d4c96"

func TestReadStun(t *testing.T) {
	vector, _ := hex.DecodeString(rfc5769Response)
	m, err := readStun(vector)
	if err != nil || m.mapped != netip.MustParseAddrPort("192.0.2.1:32853") || m.refused || hex.EncodeToString(m.id[:]) != "b7e7a701bc34d686fa87dfae" {
		t.Errorf("RFC 5769 response: %+v, %v", m, err)
	}
	tid := bytes.Repeat([]byte{3}, 12)
	if m, err := readStun(bindingReply(testBindingError, tid, netip.AddrPort{})); err != nil || !m.refused || m.mapped.IsValid() {
		t.Errorf("error response: %+v, %v", m, err)
	}
	ok := bindingReply(testBindingSuccess, tid, netip.MustParseAddrPort("10.0.0.1:5060"))
	for name, b := range map[string][]byte{
		"short":         ok[:19],
		"cookie":        append(slices.Clone(ok[:4]), append([]byte{0, 0, 0, 0}, ok[8:]...)...),
		"length":        append(slices.Clone(ok), 0, 0, 0, 0),
		"request":       bindingReply(testBindingRequest, tid, netip.AddrPort{}),
		"attribute cut": append(slices.Clone(ok[:2]), append([]byte{0, 8}, ok[4:28]...)...),
		"too large":     append(append(slices.Clone(ok[:2]), 0x05, 0xd8), append(slices.Clone(ok[4:20]), make([]byte, 1496)...)...),
	} {
		if _, err := readStun(b); err == nil {
			t.Errorf("%s: read, want refused", name)
		}
	}
}

func FuzzReadStun(f *testing.F) {
	vector, _ := hex.DecodeString(rfc5769Response)
	f.Add(vector)
	f.Add(bindingReply(testBindingSuccess, bytes.Repeat([]byte{1}, 12), netip.MustParseAddrPort("10.0.0.1:5060")))
	f.Add(bindingReply(testBindingError, bytes.Repeat([]byte{2}, 12), netip.AddrPort{}))
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := readStun(b)
		if err != nil {
			return
		}
		if !isStun(b) || len(b) > maxStun || !bytes.Equal(m.id[:], b[8:20]) {
			t.Errorf("read %x as %+v", b, m)
		}
	})
}

// waitOf returns the next wait of clock that lasts d, unreleased, and leaves the others it passes unreleased. It fails when none
// comes within five seconds.
func waitOf(t *testing.T, clock *testClock, d time.Duration) clockWait {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case w := <-clock.waits:
			if w.d == d {
				return w
			}
		case <-deadline:
			t.Fatalf("the phone never waited %v", d)
			return clockWait{}
		}
	}
}

// probe lets the next STUN interval pass: the keep-alive sends its Binding request.
func (r *keepRig) probe() {
	r.t.Helper()
	w := waitOf(r.t, r.keepClock, 27*time.Second)
	r.keepClock.advance(w.d)
	close(w.release)
}

// answerStun answers the n-th Binding request (from 1) with a success of the address it came from when ok(n), else with an
// error response.
func (r *keepRig) answerStun(ok func(n int) bool) {
	n := 0
	r.p.onStun(func(p *sipPeer, req []byte, from netip.AddrPort) {
		n++ // the read loop of the peer calls this, one at a time
		if ok(n) {
			_, _ = p.sip.WriteToUDPAddrPort(bindingReply(testBindingSuccess, req[8:20], from), from)
			return
		}
		_, _ = p.sip.WriteToUDPAddrPort(bindingReply(testBindingError, req[8:20], netip.AddrPort{}), from)
	})
}

// registeredAgain waits for n REGISTER and the phone Registered.
func (r *keepRig) registeredAgain(n int) {
	r.t.Helper()
	r.reg.await(n)
	eventually(r.t, "Registered again", func() bool { s := r.phone.Registration(); return s.State == Registered && s.Err == nil })
}

// recoveringFromTheFlow waits until the phone is Recovering with a *FlowError.
func (r *keepRig) recoveringFromTheFlow() {
	r.t.Helper()
	eventually(r.t, "Recovering with a *FlowError", func() bool {
		s := r.phone.Registration()
		var fe *FlowError
		return s.State == Recovering && errors.As(s.Err, &fe)
	})
}

// flowBackoff is the backoff after the n-th flow failure in a row (n >= 2) with the random choice in the middle: 75 % of
// min(1800 s, 30 s * 2^(n-1)) (RFC 5626 4.5).
func flowBackoff(n int) time.Duration {
	w := min(1800*time.Second, 30*time.Second<<(n-1))
	return w * 3 / 4
}

// keptSteps answers n registrations, each challenged once and granted an hour with keep=30.
func keptSteps(n int) []regStep {
	var steps []regStep
	for i := range n {
		steps = append(steps, challenge(testNonce(byte(i+1))), keptRegistered(3600, "30"))
	}
	return steps
}

func TestARepeatedFlowFailureBacksOff(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, keptSteps(3)...)
	r.answerStun(func(int) bool { return false })
	r.probe()
	r.registeredAgain(4) // the first flow failure registers again at once
	r.probe()
	r.recoveringFromTheFlow()
	w := waitOf(t, r.clock, flowBackoff(2))
	if n := len(r.reg.received()); n != 4 {
		t.Fatalf("%d REGISTER during the backoff, want 4", n)
	}
	r.keepClock.noWait(t) // no keep-alive while Recovering
	r.clock.advance(w.d)
	close(w.release)
	r.registeredAgain(6)
}

func TestAPassedProbeResetsTheFlowCount(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, keptSteps(4)...)
	r.answerStun(func(n int) bool { return n == 3 })
	r.probe() // 1: fails, registers at once
	r.registeredAgain(4)
	r.probe() // 2: fails again in a row, backs off
	r.recoveringFromTheFlow()
	w := waitOf(t, r.clock, flowBackoff(2))
	r.clock.advance(w.d)
	close(w.release)
	r.registeredAgain(6)
	r.probe() // 3: passes: the flow of this registration was successful (RFC 5626 4.5)
	r.probe() // 4: fails: the first failure in a row again, registers at once
	r.registeredAgain(8)
}

func TestSixFlowFailuresFail(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, keptSteps(maxRecoveries+1)...)
	r.answerStun(func(int) bool { return false })
	for i := 1; i <= maxRecoveries; i++ {
		r.probe()
		if i > 1 {
			r.recoveringFromTheFlow()
			w := waitOf(t, r.clock, flowBackoff(i))
			if n := len(r.reg.received()); n != 2*i {
				t.Fatalf("flow failure %d: %d REGISTER during the backoff, want %d", i, n, 2*i)
			}
			r.clock.advance(w.d)
			close(w.release)
		}
		r.registeredAgain(2 + 2*i)
	}
	r.probe()
	eventually(t, "Failed with a *FlowError", func() bool {
		s := r.phone.Registration()
		var fe *FlowError
		return s.State == Failed && errors.As(s.Err, &fe)
	})
	r.keepClock.noWait(t)
	if n := len(r.reg.received()); n != 2+2*maxRecoveries {
		t.Errorf("%d REGISTER, want %d: the failure after the last recovery registers no more", n, 2+2*maxRecoveries)
	}
}

func TestARefreshDueWithAQueuedFlowFailureRegistersOnce(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(60, "30"), challenge(testNonce(2)), keptRegistered(3600, "30"))
	r.answerStun(func(int) bool { return false })
	due := r.clock.nextWait(t) // the refresh at 30 s
	interval := waitOf(t, r.keepClock, 27*time.Second)
	r.clock.advance(due.d)
	r.keepClock.advance(interval.d)
	close(interval.release) // the probe fails and queues a flow failure, while the refresh is due: either may be taken first
	close(due.release)
	r.registeredAgain(4)
	waitOf(t, r.keepClock, 27*time.Second) // the keep-alive of the new registration
	r.clock.nextWait(t)                    // the upkeep waits again
	if n := len(r.reg.received()); n != 4 {
		t.Errorf("%d REGISTER, want 4: one exchange", n)
	}
	l := linkOf(r.phone)
	l.mu.Lock()
	w := l.watch
	l.mu.Unlock()
	w.mu.Lock()
	pending := w.pending
	w.mu.Unlock()
	if pending.kind != outcomeNone {
		t.Errorf("outcome %v pending, want none", pending)
	}
}

// sentinel sends the phone a SIP request from the proxy after what was sent before and waits for its answer: the read loop has
// handled everything before it. It returns the Call-ID of the request, whose log lines the caller leaves out (logSince).
func (r *keepRig) sentinel() string {
	r.t.Helper()
	callID := rand.Text()
	text := fmt.Sprintf("OPTIONS sip:lab@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP %s;rport;branch=z9hG4bK%s\r\nFrom: <sip:proxy@x>;tag=p\r\nTo: <sip:lab@x>\r\nCall-ID: %s\r\nCSeq: 1 OPTIONS\r\nContent-Length: 0\r\n\r\n", r.p.sip.LocalAddr(), callID, callID)
	r.toPhone([]byte(text))
	eventually(r.t, "the answer to the sentinel", func() bool {
		return slices.ContainsFunc(r.p.received(""), func(m message) bool { return m.get("Call-ID") == callID })
	})
	return callID
}

// subscribed waits until the subscription to the reg event stands, which runs beside the registration. From then on the phone
// logs nothing on its own: the subscription waits on a clock of the test.
func (r *keepRig) subscribed() {
	r.t.Helper()
	eventually(r.t, "subscribed", func() bool { return strings.Contains(r.log.String(), "subscribed to the reg event") })
	r.sentinel()
}

// logSince returns the lines logged after before, without those of the sentinel whose Call-ID is skip: the transaction of sipgo,
// named by its branch, and the answer of the phone to an OPTIONS.
func (r *keepRig) logSince(before, skip string) []string {
	var out []string
	for line := range strings.Lines(strings.TrimPrefix(r.log.String(), before)) {
		if !strings.Contains(line, skip) && !strings.Contains(line, "method=OPTIONS") {
			out = append(out, line)
		}
	}
	return out
}

func TestStunFromAnotherSourceIsNoReply(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), keptRegistered(3600, "30"))
	r.subscribed()
	r.probe()
	req := r.p.awaitStun(1)[0].data
	waitOf(t, r.keepClock, stunRTO) // the probe waits for its reply
	before := r.log.String()
	l := linkOf(r.phone)
	reply := bindingReply(testBindingSuccess, req[8:20], r.local)
	proxy := r.p.sip.LocalAddr().(*net.UDPAddr).AddrPort()
	l.heardStun(reply, netip.AddrPortFrom(netip.MustParseAddr("10.0.0.1"), proxy.Port())) // another IP, the port of the proxy
	l.heardStun(reply, netip.AddrPortFrom(proxy.Addr(), proxy.Port()+1))                  // the IP of the proxy, another port
	other := loopback(t)
	if _, err := other.WriteToUDPAddrPort(reply, r.local); err != nil { // through the socket, from another port
		t.Fatal(err)
	}
	skip := r.sentinel()
	r.keepClock.noWait(t) // still waiting for its reply
	if lines := r.logSince(before, skip); len(lines) != 0 {
		t.Errorf("STUN from another source reached the log: %q", lines)
	}
	r.toPhone(reply)
	waitOf(t, r.keepClock, 27*time.Second) // the reply from the proxy counts: the next interval
	if n := len(r.reg.received()); n != 2 {
		t.Errorf("%d REGISTER, want 2", n)
	}
}
