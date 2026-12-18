// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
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
	"sync/atomic"
	"testing"
	"time"
)

// The subscriber of the tests. RES is the one of test set 1 of TS 35.208, a public value.
const (
	testIMPI   = "alice@ims.example"
	testIMPU   = "sip:alice@ims.example"
	testDomain = "ims.example"
	testRES    = "a54211d5e3ba50bf"
)

var testServiceRoute = []string{"<sip:orig@scscf.ims.example:6060;lr>", "<sip:term@x;lr>"}

// registrar is the P-CSCF and S-CSCF of the tests. It reads REGISTER with the parser of the tests, not with sipgo. Each new
// transaction (by the branch of its Via) takes the next step; a repeat of a transaction gets the answer the step gave, unless it
// was dropped once.
type registrar struct {
	t *testing.T

	mu        sync.Mutex
	steps     []regStep
	answers   map[string]string // branch: the answer, for repeats
	dropped   map[string]bool   // branch: the first answer was dropped
	registers []message         // the new transactions, in order
	all       []message         // every REGISTER datagram, repeats included
}

// regStep answers one new REGISTER transaction. drop: the answer is lost once, and only the repeat of the request gets it. An
// empty answer is no answer.
type regStep func(m message) (answer string, drop bool)

func newRegistrar(t *testing.T, p *sipPeer, steps ...regStep) *registrar {
	t.Helper()
	r := &registrar{t: t, steps: steps, answers: map[string]string{}, dropped: map[string]bool{}}
	p.mu.Lock()
	p.registrar = r
	p.mu.Unlock()
	return r
}

func viaBranch(m message) string {
	_, branch, _ := strings.Cut(m.get("Via"), "branch=")
	branch, _, _ = strings.Cut(branch, ";")
	return branch
}

func (r *registrar) handle(p *sipPeer, m message) {
	branch := viaBranch(m)
	r.mu.Lock()
	r.all = append(r.all, m)
	if answer, ok := r.answers[branch]; ok {
		r.mu.Unlock()
		if answer != "" {
			p.send(answer)
		}
		return
	}
	var step regStep = deregisterOrRefuse
	if len(r.registers) < len(r.steps) {
		step = r.steps[len(r.registers)]
	}
	r.registers = append(r.registers, m)
	r.mu.Unlock()
	answer, drop := step(m)
	r.mu.Lock()
	r.answers[branch] = answer
	r.mu.Unlock()
	if !drop && answer != "" {
		p.send(answer)
	}
}

// answerNow answers m now and every repeat of it from then on.
func (r *registrar) answerNow(p *sipPeer, m message, answer string) {
	r.mu.Lock()
	r.answers[viaBranch(m)] = answer
	r.mu.Unlock()
	p.send(answer)
}

func (r *registrar) received() []message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.registers)
}

func (r *registrar) await(n int) []message {
	r.t.Helper()
	eventually(r.t, fmt.Sprintf("%d REGISTER", n), func() bool { return len(r.received()) >= n })
	return r.received()
}

// deregisterOrRefuse is what the registrar does once the steps are used up: a de-REGISTER is taken without a challenge, any other
// REGISTER refused.
func deregisterOrRefuse(m message) (string, bool) {
	if m.get("Expires") == "0" {
		return regReply(m, "200 OK"), false
	}
	return regReply(m, "500 Out Of Steps"), false
}

func regReply(m message, status string, extra ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "SIP/2.0 %s\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=reg\r\nCall-ID: %s\r\nCSeq: %s\r\n", status, m.get("Via"), m.get("From"), m.get("To"), m.get("Call-ID"), m.get("CSeq"))
	for _, h := range extra {
		b.WriteString(h + "\r\n")
	}
	b.WriteString("Content-Length: 0\r\n\r\n")
	return b.String()
}

// testNonce is the nonce of challenge n: RAND of sixteen bytes n, and an AUTN that the fake AKA does not check.
func testNonce(n byte) string {
	return base64.StdEncoding.EncodeToString(append(bytes.Repeat([]byte{n}, 16), bytes.Repeat([]byte{0xa0 + n}, 16)...))
}

func wwwAKA(nonce, extra string) string {
	return fmt.Sprintf(`WWW-Authenticate: Digest realm=%q, nonce=%q, algorithm=AKAv1-MD5%s`, testDomain, nonce, extra)
}

// challenge answers with a 401 that carries nonce.
func challenge(nonce string) regStep {
	return func(m message) (string, bool) {
		return regReply(m, "401 Unauthorized", wwwAKA(nonce, `, qop="auth"`)), false
	}
}

func status(line string) regStep {
	return func(m message) (string, bool) { return regReply(m, line), false }
}

// registered answers with the 200 of a registration that is granted for expires seconds in the Contact.
func registered(expires int, route ...string) regStep {
	return func(m message) (string, bool) {
		extra := []string{
			fmt.Sprintf("Contact: %s;expires=%d", m.get("Contact"), expires),
			"P-Associated-URI: <sip:alice@ims.example>, <tel:+15551234>",
		}
		for _, r := range route {
			extra = append(extra, "Service-Route: "+r)
		}
		return regReply(m, "200 OK", extra...), false
	}
}

// digestParams reads the parameters of a Digest header, with its own small reader.
func digestParams(t *testing.T, value string) map[string]string {
	t.Helper()
	rest, ok := strings.CutPrefix(value, "Digest ")
	if !ok {
		t.Fatalf("not a Digest header: %q", value)
	}
	out := map[string]string{}
	for part := range strings.SplitSeq(rest, ",") {
		name, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			t.Fatalf("parameter without value in %q", value)
		}
		out[name] = strings.Trim(v, `"`)
	}
	return out
}

// testDigest is the digest of RFC 2617, written here apart from the phone's.
func testDigest(method, uri, user, realm string, password []byte, nonce, qop, nc, cnonce string) string {
	h := func(s []byte) string { sum := md5.Sum(s); return hex.EncodeToString(sum[:]) }
	ha1 := h(append([]byte(user+":"+realm+":"), password...))
	ha2 := h([]byte(method + ":" + uri))
	if qop == "" {
		return h([]byte(ha1 + ":" + nonce + ":" + ha2))
	}
	return h([]byte(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":" + qop + ":" + ha2))
}

// checkAnswer checks the Authorization of m: the digest of RES (or of an empty password with auts) over the nonce.
func checkAnswer(t *testing.T, m message, nonce string, password []byte) map[string]string {
	t.Helper()
	d := digestParams(t, m.get("Authorization"))
	want := testDigest("REGISTER", "sip:"+testDomain, testIMPI, testDomain, password, nonce, d["qop"], d["nc"], d["cnonce"])
	if d["username"] != testIMPI || d["realm"] != testDomain || d["uri"] != "sip:"+testDomain || d["nonce"] != nonce ||
		d["algorithm"] != "AKAv1-MD5" || d["response"] != want {
		t.Errorf("Authorization %v, want the digest over nonce %s", d, nonce)
	}
	return d
}

// fakeAKA answers challenges as told, one reply per call; the last reply repeats.
type fakeAKA struct {
	mu      sync.Mutex
	replies []akaReply
	rands   [][]byte
}

type akaReply struct {
	result AKAResult
	err    error
}

func (f *fakeAKA) Authenticate(rand, _ []byte) (AKAResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rands = append(f.rands, slices.Clone(rand))
	r := f.replies[min(len(f.rands), len(f.replies))-1]
	return AKAResult{RES: slices.Clone(r.result.RES), AUTS: slices.Clone(r.result.AUTS)}, r.err // the phone clears RES after use
}

func (f *fakeAKA) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rands)
}

func resReply(t *testing.T) akaReply {
	t.Helper()
	return akaReply{result: AKAResult{RES: hx(t, testRES)}}
}

// testClock is the clock of the tests: a wall clock and a monotonic reading that the test moves, together or apart, and the waits
// of the phone, which last until the test releases them. No test sleeps for the phone.
type testClock struct {
	mu    sync.Mutex
	at    time.Time
	mono  time.Duration
	waits chan clockWait
}

// clockWait is one wait of the phone; it ends when release is closed.
type clockWait struct {
	d       time.Duration
	release chan struct{}
}

func newTestClock() *testClock {
	return &testClock{at: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC), waits: make(chan clockWait)}
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) monotonic() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mono
}

// advance moves both clocks, as time passes.
func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
	c.mono += d
}

// stepWall moves the wall clock only, as when it is set or the device slept.
func (c *testClock) stepWall(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// advanceMono moves the monotonic reading only.
func (c *testClock) advanceMono(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mono += d
}

func (c *testClock) wait(ctx context.Context, d time.Duration) error {
	w := clockWait{d: d, release: make(chan struct{})}
	select {
	case c.waits <- w:
	case <-ctx.Done():
		return fmt.Errorf("test clock: %w", context.Cause(ctx))
	}
	select {
	case <-w.release:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("test clock: %w", context.Cause(ctx))
	}
}

// nextWait returns the next wait of the phone, not yet released.
func (c *testClock) nextWait(t *testing.T) clockWait {
	t.Helper()
	select {
	case w := <-c.waits:
		return w
	case <-time.After(5 * time.Second):
		t.Fatal("the phone never waited")
		return clockWait{}
	}
}

// noWait fails when the phone waits again within a short time: its upkeep has ended.
func (c *testClock) noWait(t *testing.T) {
	t.Helper()
	select {
	case w := <-c.waits:
		t.Errorf("the phone waits %v; want its upkeep ended", w.d)
	case <-time.After(150 * time.Millisecond):
	}
}

// elapse lets the next wait of the phone pass: both clocks move by it. It returns how long the phone waited.
func (c *testClock) elapse(t *testing.T) time.Duration {
	t.Helper()
	w := c.nextWait(t)
	c.advance(w.d)
	close(w.release)
	return w.d
}

func subscriberConfig(p *sipPeer, aka AKA) Config {
	return Config{
		Bind: netip.MustParseAddrPort("127.0.0.1:0"), Proxy: p.sip.LocalAddr().(*net.UDPAddr).AddrPort(),
		Subscriber: &Subscriber{IMPI: testIMPI, IMPU: testIMPU, AKA: aka}, Log: slog.New(slog.DiscardHandler),
	}
}

// registeredPhone returns a phone with the subscriber of the tests, on a clock of the test, which it closes when the test ends.
func registeredPhone(t *testing.T, p *sipPeer, aka AKA) (*Phone, *testClock) {
	t.Helper()
	return phoneWith(t, subscriberConfig(p, aka))
}

// phoneWith returns a phone of cfg on a clock of the test, whose random choice of a backoff is always the middle, which it closes
// when the test ends.
func phoneWith(t *testing.T, cfg Config) (*Phone, *testClock) {
	t.Helper()
	phone, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	clock := newTestClock()
	phone.now, phone.mono, phone.wait, phone.random = clock.now, clock.monotonic, clock.wait, func() float64 { return 0.5 }
	phone.byeLimit, phone.inviteLimit, phone.closeLimit = 400*time.Millisecond, time.Second, 2*time.Second
	t.Cleanup(func() { _ = phone.Close() })
	return phone, clock
}

func asRegisterError(t *testing.T, err error) *RegisterError {
	t.Helper()
	var re *RegisterError
	if !errors.As(err, &re) {
		t.Fatalf("%v (%T), want a *RegisterError", err, err)
	}
	return re
}

func linkOf(phone *Phone) *link {
	phone.mu.Lock()
	defer phone.mu.Unlock()
	return phone.link
}

func TestAPhoneRegistersWithIMSAKAOfTestSet1(t *testing.T) {
	p := newSIPPeer(t)
	ref := set1(t)
	sqn := sqnValue(hx(t, set1SQN))
	nonce := base64.StdEncoding.EncodeToString(append(slices.Clone(ref.rand), ref.autn(sqn, hx(t, set1AMF))...))
	milenage := newSet1(t, sqn-1)
	reg := newRegistrar(t, p, func(m message) (string, bool) {
		return regReply(m, "401 Unauthorized", wwwAKA(nonce, `, ck="00112233445566778899aabbccddeeff", ik="ffeeddccbbaa99887766554433221100"`)), false
	}, func(m message) (string, bool) {
		checkAnswer(t, m, nonce, hx(t, set1RES))
		return registered(3600, testServiceRoute...)(m)
	})
	phone, clock := registeredPhone(t, p, milenage)
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := reg.received()
	if len(got) != 2 {
		t.Fatalf("%d REGISTER, want 2", len(got))
	}
	first, second := got[0], got[1]
	d := digestParams(t, first.get("Authorization"))
	if first.uri != "sip:"+testDomain || d["username"] != testIMPI || d["realm"] != testDomain || d["nonce"] != "" ||
		d["response"] != "" || d["uri"] != "sip:"+testDomain || d["algorithm"] != "AKAv1-MD5" {
		t.Errorf("first REGISTER %s with %v, want the empty AKA form for the home domain", first.uri, d)
	}
	contact := first.get("Contact")
	if first.get("Expires") != "600000" || first.get("Supported") != "path" || !strings.HasPrefix(first.get("From"), "<"+testIMPU+">;tag=") ||
		first.get("To") != "<"+testIMPU+">" || !strings.HasPrefix(contact, "<sip:") || strings.HasPrefix(contact, "<sip:lab@") {
		t.Errorf("first REGISTER %v", first.headers)
	}
	if second.get("Call-ID") != first.get("Call-ID") || first.get("CSeq") != "1 REGISTER" || second.get("CSeq") != "2 REGISTER" ||
		viaBranch(first) == viaBranch(second) || second.get("Contact") != contact {
		t.Errorf("the second REGISTER is not the next request of the same registration: %v then %v", first.headers, second.headers)
	}
	if milenage.SQN() != sqn {
		t.Errorf("SQN %x after the challenge, want %x", milenage.SQN(), sqn)
	}
	r := phone.Registration()
	if r.State != Registered || r.Identity != testIMPU || !slices.Equal(r.AssociatedURIs, []string{testIMPU, "tel:+15551234"}) ||
		!slices.Equal(r.ServiceRoute, testServiceRoute) || !r.Expires.Equal(clock.now().Add(3600*time.Second)) || r.Err != nil {
		t.Errorf("registration %+v", r)
	}
	if err := phone.Register(t.Context()); !errors.Is(err, ErrRegistered) {
		t.Errorf("a second Register: %v, want ErrRegistered", err)
	}
}

func TestTheDigestOfRFC2617AndOfAnAKAAnswerAreKnown(t *testing.T) {
	// The first value is the example of RFC 2617, 3.5. The others were computed with Python's hashlib, apart from this code.
	const mufasaNonce = "dcd98b7102dd2f0e8b11d0f600bfb0c093"
	const akaNonce = "I1U8vpY3qJ0hiuZNrke/Nf/////////////////////w=="
	res := hx(t, testRES)
	for name, c := range map[string]struct {
		got, want string
	}{
		"RFC 2617 with qop": {digestResponse("GET", "/dir/index.html", "Mufasa", "testrealm@host.com", []byte("Circle Of Life"), mufasaNonce, "auth", "00000001", "0a4f113b"), "6629fae49393a05397450978507c4ef1"},
		"RFC 2617 without":  {digestResponse("GET", "/dir/index.html", "Mufasa", "testrealm@host.com", []byte("Circle Of Life"), mufasaNonce, "", "", ""), "670fd8c2df070c60b045671b8b24ff02"},
		"AKA without qop":   {digestResponse("REGISTER", "sip:ims.example", testIMPI, testDomain, res, akaNonce, "", "", ""), "6889b37d6b2a8fe2fa165b4bfd791fd5"},
		"AKA with qop":      {digestResponse("REGISTER", "sip:ims.example", testIMPI, testDomain, res, akaNonce, "auth", "00000001", "0a4f113b"), "10c3cf3d9c4718aa4fdc681174cf929b"},
		"empty password":    {digestResponse("REGISTER", "sip:ims.example", testIMPI, testDomain, nil, akaNonce, "", "", ""), "7dd421cc58fd4839b8335d2a37ce912e"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %s", name, c.got, c.want)
		}
	}
}

func TestAChallengeWithoutQopIsAnsweredWithoutQop(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{resReply(t)}}
	reg := newRegistrar(t, p, func(m message) (string, bool) {
		return regReply(m, "401 Unauthorized", wwwAKA(testNonce(1), `, opaque="op1"`)), false
	}, registered(600))
	phone, _ := registeredPhone(t, p, aka)
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	d := checkAnswer(t, reg.received()[1], testNonce(1), hx(t, testRES))
	if _, ok := d["qop"]; ok || d["opaque"] != "op1" {
		t.Errorf("answer %v, want no qop and the opaque of the challenge", d)
	}
}

func TestARefusedRegistrationSaysWhyAndKeepsTheSocket(t *testing.T) {
	for _, c := range []struct {
		name   string
		steps  []regStep
		status int
		sent   int
	}{
		{"403 to the answer", []regStep{challenge(testNonce(1)), status("403 Forbidden")}, 403, 2},
		{"404 at once", []regStep{status("404 Not Found")}, 404, 1},
		{"503 at once", []regStep{status("503 Service Unavailable")}, 503, 1},
		{"423 without a longer Min-Expires", []regStep{statusWith("423 Interval Too Brief", "Min-Expires: 300")}, 423, 1},
		{"423 twice", []regStep{statusWith("423 Interval Too Brief", "Min-Expires: 700000"), statusWith("423 Interval Too Brief", "Min-Expires: 800000")}, 423, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newSIPPeer(t)
			reg := newRegistrar(t, p, c.steps...)
			phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
			err := phone.Register(t.Context())
			if re := asRegisterError(t, err); re.Status != c.status || re.Unknown || !strings.Contains(err.Error(), strconv.Itoa(c.status)) {
				t.Errorf("Register: %#v", re)
			}
			if n := len(reg.received()); n != c.sent {
				t.Errorf("%d REGISTER, want %d", n, c.sent)
			}
			var cause *RegisterError
			if r := phone.Registration(); r.State != Failed || !errors.As(r.Err, &cause) || cause.Status != c.status {
				t.Errorf("registration %+v, want Failed with the refusal as Err", r)
			}
			// The link is held while a binding may exist; a retry goes out from the same port.
			before := sourceOf(p)
			if linkOf(phone) == nil {
				t.Fatal("the socket was released after a failed registration")
			}
			_ = phone.Register(t.Context())
			if after := sourceOf(p); after != before {
				t.Errorf("the retry came from %v, want %v", after, before)
			}
		})
	}
}

func TestAWrongMACIsAnsweredOnceWithAnEmptyResponse(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{{err: ErrNetworkAuthentication}}}
	reg := newRegistrar(t, p, challenge(testNonce(1)), challenge(testNonce(2)))
	phone, _ := registeredPhone(t, p, aka)
	if err := phone.Register(t.Context()); !errors.Is(err, ErrNetworkAuthentication) {
		t.Fatalf("Register: %v, want ErrNetworkAuthentication", err)
	}
	got := reg.received()
	if len(got) != 2 || aka.calls() != 1 {
		t.Fatalf("%d REGISTER and %d AKA calls, want 2 and 1", len(got), aka.calls())
	}
	d := digestParams(t, got[1].get("Authorization"))
	if _, auts := d["auts"]; auts || d["response"] != "" || d["nonce"] != testNonce(1) {
		t.Errorf("answer to a wrong MAC %v, want an empty response and no auts", d)
	}
	if s := phone.Registration().State; s != Failed {
		t.Errorf("state %v, want Failed", s)
	}
}

func TestAnOutOfRangeSQNIsResynchronisedAndTheNewChallengeAnswered(t *testing.T) {
	p := newSIPPeer(t)
	auts := bytes.Repeat([]byte{0x5a}, 14)
	aka := &fakeAKA{replies: []akaReply{{result: AKAResult{AUTS: auts}}, resReply(t)}}
	reg := newRegistrar(t, p, challenge(testNonce(1)), func(m message) (string, bool) {
		d := checkAnswer(t, m, testNonce(1), nil)
		if d["auts"] != base64.StdEncoding.EncodeToString(auts) {
			t.Errorf("auts %q", d["auts"])
		}
		return challenge(testNonce(2))(m)
	}, func(m message) (string, bool) {
		checkAnswer(t, m, testNonce(2), hx(t, testRES))
		return registered(600)(m)
	})
	phone, _ := registeredPhone(t, p, aka)
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(reg.received()); n != 3 || aka.calls() != 2 {
		t.Errorf("%d REGISTER and %d AKA calls, want 3 and 2", n, aka.calls())
	}
	if _, ok := digestParams(t, reg.received()[2].get("Authorization"))["auts"]; ok {
		t.Error("the answer with RES still carries auts")
	}
}

func TestAtMostThreeRegistersAreSentPerRegister(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{{result: AKAResult{AUTS: bytes.Repeat([]byte{1}, 14)}}}}
	reg := newRegistrar(t, p, challenge(testNonce(1)), challenge(testNonce(2)), challenge(testNonce(3)), registered(600))
	phone, _ := registeredPhone(t, p, aka)
	err := phone.Register(t.Context())
	if re := asRegisterError(t, err); re.Status != 401 || re.Unknown {
		t.Errorf("Register: %#v, want a RegisterError of the last 401", re)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(reg.received()); n != 3 {
		t.Errorf("%d REGISTER, want 3", n)
	}
}

func TestALost200IsTakenFromTheRepeat(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{resReply(t)}}
	reg := newRegistrar(t, p, challenge(testNonce(1)), func(m message) (string, bool) {
		answer, _ := registered(600)(m)
		return answer, true
	})
	phone, _ := registeredPhone(t, p, aka)
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	reg.mu.Lock()
	all := len(reg.all)
	reg.mu.Unlock()
	if n := len(reg.received()); n != 2 || all < 3 || aka.calls() != 1 {
		t.Errorf("%d transactions, %d datagrams, %d AKA calls; want 2, a repeat, and 1", n, all, aka.calls())
	}
}

func TestARepeated401IsIgnoredAndTheSameNonceAgainIsRefused(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{resReply(t)}}
	var reg atomic.Pointer[registrar] // read by the goroutine below, so set through an atomic
	reg.Store(newRegistrar(t, p, func(m message) (string, bool) {
		answer, _ := challenge(testNonce(1))(m)
		go func() { // the same 401 three times, the last after the answer went out
			p.send(answer)
			reg.Load().await(2)
			p.send(answer)
		}()
		return answer, false
	}, challenge(testNonce(1))))
	phone, _ := registeredPhone(t, p, aka)
	err := phone.Register(t.Context())
	if re := asRegisterError(t, err); re.Status != 401 {
		t.Errorf("Register: %#v, want the repeated nonce refused", re)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(reg.Load().received()); n != 2 || aka.calls() != 1 {
		t.Errorf("%d REGISTER and %d AKA calls, want 2 and 1", n, aka.calls())
	}
}

func TestAChallengeOtherThanAKAIsRefused(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{resReply(t)}}
	reg := newRegistrar(t, p, func(m message) (string, bool) {
		return regReply(m, "401 Unauthorized", `WWW-Authenticate: Digest realm="ims.example", nonce="abc", algorithm=MD5`), false
	})
	phone, _ := registeredPhone(t, p, aka)
	if re := asRegisterError(t, phone.Register(t.Context())); re.Status != 401 {
		t.Errorf("Register: %#v", re)
	}
	if n := len(reg.received()); n != 1 || aka.calls() != 0 {
		t.Errorf("%d REGISTER and %d AKA calls, want 1 and 0", n, aka.calls())
	}
}

func TestAnUnchallenged200IsRefusedButMayBeUnregistered(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, registered(600))
	phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	re := asRegisterError(t, phone.Register(t.Context()))
	if re.Status != 200 || re.Reason != "unauthenticated" || phone.Registration().State != Failed {
		t.Errorf("Register: %#v, state %v", re, phone.Registration().State)
	}
	if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("Dial: %v, want ErrNotRegistered", err)
	}
	port := sourceOf(p)
	// The de-REGISTER is taken without a challenge: that counts as done.
	if err := phone.Unregister(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := reg.received()
	if len(got) != 2 || got[1].get("Expires") != "0" || got[1].get("Call-ID") != got[0].get("Call-ID") || got[1].get("CSeq") != "2 REGISTER" {
		t.Errorf("de-REGISTER %v", got[len(got)-1].headers)
	}
	if s := phone.Registration().State; s != Unregistered || linkOf(phone) != nil {
		t.Errorf("state %v, link %v; want Unregistered and the socket released", s, linkOf(phone))
	}
	if conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(port)); err != nil {
		t.Errorf("the SIP port is still bound after Unregister: %v", err)
	} else {
		_ = conn.Close()
	}
}

func TestAnUnregisterIsChallengedAndAnsweredLikeARegister(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{resReply(t)}}
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(600), challenge(testNonce(2)), func(m message) (string, bool) {
		checkAnswer(t, m, testNonce(2), hx(t, testRES))
		return regReply(m, "200 OK"), false
	})
	phone, _ := registeredPhone(t, p, aka)
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := phone.Unregister(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := reg.received()
	if len(got) != 4 || got[2].get("Expires") != "0" || got[3].get("Expires") != "0" || got[3].get("CSeq") != "4 REGISTER" ||
		got[3].get("Call-ID") != got[0].get("Call-ID") || aka.calls() != 2 {
		t.Errorf("%d REGISTER, %d AKA calls", len(got), aka.calls())
	}
	if err := phone.Unregister(t.Context()); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("a second Unregister: %v, want ErrNotRegistered", err)
	}
}

func TestARegistrationWithoutServiceRouteCallsWithoutRoute(t *testing.T) {
	p := newSIPPeer(t)
	newRegistrar(t, p, challenge(testNonce(1)), registered(600))
	phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := phone.Registration(); r.State != Registered || len(r.ServiceRoute) != 0 {
		t.Errorf("registration %+v", r)
	}
	dial(t, phone)
	if invite := p.await("INVITE", 1)[0]; len(invite.all("Route")) != 0 {
		t.Errorf("INVITE with Route %q", invite.all("Route"))
	}
}

func TestDialNeedsALiveRegistrationAndCallsOverItsServiceRoute(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60, testServiceRoute...))
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrNotRegistered) {
		t.Fatalf("Dial before Register: %v, want ErrNotRegistered", err)
	}
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	call := dial(t, phone)
	invite := p.await("INVITE", 1)[0]
	if invite.get("Route") != strings.Join(testServiceRoute, ", ") || invite.get("Contact") != reg.received()[0].get("Contact") ||
		invite.get("P-Preferred-Identity") != "<"+testIMPU+">" || !strings.HasPrefix(invite.get("From"), "<"+testIMPU+">") {
		t.Errorf("INVITE %v", invite.headers)
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	clock.advance(60 * time.Second)
	if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("Dial past Expires: %v, want ErrNotRegistered", err)
	}
	if r := phone.Registration(); r.State != Registered || !r.Expires.Equal(clock.now()) {
		t.Errorf("registration past its deadline %+v, want Registered with the deadline", r)
	}
	if n := len(p.received("INVITE")); n != 1 {
		t.Errorf("%d INVITE, want 1", n)
	}
}

func TestTheExpiryOfTheHeaderCountsWhenTheContactHasNone(t *testing.T) {
	p := newSIPPeer(t)
	newRegistrar(t, p, challenge(testNonce(1)), func(m message) (string, bool) {
		return regReply(m, "200 OK", "Contact: <sip:someone-else@192.0.2.1>;expires=99", "Expires: 1800"), false
	})
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	phone.cfg.Subscriber.ExpiresSeconds = 3600
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := phone.Registration(); !r.Expires.Equal(clock.now().Add(1800*time.Second)) || r.Identity != testIMPU {
		t.Errorf("registration %+v, want 1800 s from the Expires header and the IMPU as identity", r)
	}
}

func TestARegistrationWithoutAnAnswerHasAnUnknownOutcome(t *testing.T) {
	t.Run("Timer F", func(t *testing.T) {
		p := newSIPPeer(t)
		reg := newRegistrar(t, p, func(message) (string, bool) { return "", false })
		phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
		began := time.Now()
		re := asRegisterError(t, phone.Register(t.Context()))
		if !re.Unknown || time.Since(began) < time.Second {
			t.Errorf("Register: %#v after %v, want an unknown outcome after Timer F (1.28 s)", re, time.Since(began))
		}
		reg.mu.Lock()
		repeats := len(reg.all)
		reg.mu.Unlock()
		if repeats < 3 || phone.Registration().State != Failed || linkOf(phone) == nil {
			t.Errorf("%d datagrams, state %v; want repeats, Failed and the socket held", repeats, phone.Registration().State)
		}
	})
	t.Run("the context ends", func(t *testing.T) {
		p := newSIPPeer(t)
		reg := newRegistrar(t, p, func(message) (string, bool) { return "", false })
		phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
		ctx, cancel := context.WithCancel(t.Context())
		go func() { reg.await(1); cancel() }()
		err := phone.Register(ctx)
		if re := asRegisterError(t, err); !re.Unknown || !errors.Is(err, context.Canceled) {
			t.Errorf("Register: %#v", re)
		}
		if s := phone.Registration().State; s != Failed {
			t.Errorf("state %v, want Failed", s)
		}
		// Unregister is always allowed after an unknown outcome.
		if err := phone.Unregister(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := reg.received(); len(got) != 2 || got[1].get("Expires") != "0" {
			t.Errorf("%d REGISTER, want the de-REGISTER after the first", len(got))
		}
	})
}

func TestConcurrentRegistrationsAreRefused(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, func(message) (string, bool) { return "", false })
	phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	done := make(chan error, 1)
	go func() { done <- phone.Register(t.Context()) }()
	first := reg.await(1)[0]
	if err := phone.Register(t.Context()); !errors.Is(err, ErrRegistering) {
		t.Errorf("a second Register: %v, want ErrRegistering", err)
	}
	if err := phone.Unregister(t.Context()); !errors.Is(err, ErrRegistering) {
		t.Errorf("Unregister during Register: %v, want ErrRegistering", err)
	}
	if err := phone.Close(); !errors.Is(err, ErrRegistering) {
		t.Errorf("Close during Register: %v, want ErrRegistering", err)
	}
	reg.answerNow(p, first, regReply(first, "403 Forbidden"))
	if re := asRegisterError(t, <-done); re.Status != 403 {
		t.Errorf("Register: %#v", re)
	}
}

func TestNoInviteLeavesDuringADeregistration(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(600), func(message) (string, bool) { return "", false })
	phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- phone.Unregister(t.Context()) }()
	dereg := reg.await(3)[2]
	if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrRegistering) {
		t.Errorf("Dial during Unregister: %v, want ErrRegistering", err)
	}
	reg.answerNow(p, dereg, regReply(dereg, "200 OK"))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("Dial after Unregister: %v, want ErrNotRegistered", err)
	}
	if n := len(p.received("INVITE")); n != 0 {
		t.Errorf("%d INVITE, want none", n)
	}
}

func TestUnregisterAndCloseWaitForTheCall(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(600))
	phone, _ := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	call := dial(t, phone)
	if err := phone.Unregister(t.Context()); !errors.Is(err, ErrBusy) {
		t.Errorf("Unregister during a call: %v, want ErrBusy", err)
	}
	if err := phone.Close(); !errors.Is(err, ErrBusy) {
		t.Errorf("Close during a call: %v, want ErrBusy", err)
	}
	if n := len(reg.received()); n != 2 || linkOf(phone) == nil || phone.Registration().State != Registered {
		t.Errorf("%d REGISTER, state %v; want nothing sent and the registration kept", n, phone.Registration().State)
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := phone.Unregister(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestCloseUnregistersAndLeavesNothingRunning(t *testing.T) {
	p := newSIPPeer(t)
	before := runtime.NumGoroutine()
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(600))
	phone, err := New(subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}}))
	if err != nil {
		t.Fatal(err)
	}
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	port := sourceOf(p)
	if err := phone.Close(); err != nil {
		t.Fatal(err)
	}
	if got := reg.received(); len(got) != 3 || got[2].get("Expires") != "0" {
		t.Errorf("%d REGISTER, want a de-REGISTER last", len(got))
	}
	if s := phone.Registration().State; s != Unregistered || linkOf(phone) != nil {
		t.Errorf("state %v after Close, want Unregistered and no socket", s)
	}
	if conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(port)); err != nil {
		t.Errorf("the SIP port is still bound after Close: %v", err)
	} else {
		_ = conn.Close()
	}
	eventually(t, "the goroutines of the phone have ended", func() bool { return runtime.NumGoroutine() <= before })
	if err := phone.Close(); err != nil {
		t.Errorf("a second Close: %v", err)
	}
}

func TestAPhoneWithoutSubscriberIsHandedItsRegistration(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	if err := phone.Register(t.Context()); err == nil {
		t.Error("a phone without Subscriber registered")
	}
	if err := phone.Unregister(t.Context()); err == nil {
		t.Error("a phone without Subscriber unregistered")
	}
	call := dial(t, phone)
	if invite := p.await("INVITE", 1)[0]; invite.get("Route") != strings.Join(testRoute, ", ") || !strings.HasPrefix(invite.get("Contact"), "<sip:lab@127.0.0.1:") {
		t.Errorf("INVITE %v", invite.headers)
	}
	if err := phone.Close(); !errors.Is(err, ErrBusy) {
		t.Errorf("Close during a call: %v, want ErrBusy", err)
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := phone.Close(); err != nil || phone.Registration().State != Unregistered {
		t.Errorf("Close: %v, state %v", err, phone.Registration().State)
	}
}

func TestNewChecksTheSubscriber(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{}
	for name, change := range map[string]func(*Config){
		"a route too":            func(c *Config) { c.Route = testRoute },
		"another identity":       func(c *Config) { c.Identity = "sip:bob@ims.example" },
		"no IMPI":                func(c *Config) { c.Subscriber.IMPI = "" },
		"an IMPI with a quote":   func(c *Config) { c.Subscriber.IMPI = `alice"@x` },
		"an IMPU of tel":         func(c *Config) { c.Subscriber.IMPU = "tel:+15551234" },
		"an IMPU without a host": func(c *Config) { c.Subscriber.IMPU = "sip:alice@" },
		"an IMPU with a header":  func(c *Config) { c.Subscriber.IMPU = "sip:alice@x\r\nVia: evil" },
		"no AKA":                 func(c *Config) { c.Subscriber.AKA = nil },
		"negative expires":       func(c *Config) { c.Subscriber.ExpiresSeconds = -1 },
	} {
		cfg := subscriberConfig(p, aka)
		sub := *cfg.Subscriber
		cfg.Subscriber = &sub
		change(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	cfg := subscriberConfig(p, aka)
	cfg.Identity = testIMPU
	phone, err := New(cfg)
	if err != nil || phone.cfg.Identity != testIMPU {
		t.Errorf("New with the IMPU as identity: %v", err)
	}
	if phone, err := New(subscriberConfig(p, aka)); err != nil || phone.cfg.Identity != testIMPU {
		t.Errorf("New without identity: %v, want the IMPU", err)
	}
}

func TestARegisterTooLargeForUDPIsRefusedBeforeItIsSent(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(600))
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Subscriber.IMPI = strings.Repeat("a", 1300) + "@ims.example"
	phone, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = phone.Close() })
	if err := phone.Register(t.Context()); err == nil || !strings.Contains(err.Error(), "1300 bytes") {
		t.Errorf("Register: %v, want the limit named", err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(reg.received()); n != 0 {
		t.Errorf("%d REGISTER sent", n)
	}
}

// logBuffer keeps every record, at every level, as text.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestNoSecretOfTheRegistrationReachesTheLog(t *testing.T) {
	p := newSIPPeer(t)
	const ck, ik = "c0ffee00c0ffee00c0ffee00c0ffee00", "1badb0021badb0021badb0021badb002"
	reg := newRegistrar(t, p, func(m message) (string, bool) {
		// A datagram that sipgo cannot parse, with the keys in it: sipgo logs what it cannot parse.
		p.send("SIP/2.0 401 Unauthorized\r\nCSeq\r\nWWW-Authenticate: Digest ck=\"" + ck + "\"\r\n\r\n")
		return regReply(m, "401 Unauthorized", wwwAKA(testNonce(1), fmt.Sprintf(`, ck=%q, ik=%q`, ck, ik))), false
	}, registered(600))
	logs := &logBuffer{}
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	phone, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := phone.Close(); err != nil {
		t.Fatal(err)
	}
	response := digestParams(t, reg.received()[1].get("Authorization"))["response"]
	text := logs.String()
	if !strings.Contains(text, "REGISTER") {
		t.Fatalf("the log is empty or says nothing of REGISTER: %q", text)
	}
	secrets := map[string]string{
		"CK": ck, "IK": ik, "RES": testRES, "the response": response, "the nonce": testNonce(1),
		"Authorization": "Authorization", "WWW-Authenticate": "WWW-Authenticate",
	}
	for name, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Errorf("%s reached the log", name)
		}
	}
}
