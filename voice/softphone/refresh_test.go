// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
)

// regEvents is a Listener that keeps every registration it is given; on, when set, runs in the callback.
type regEvents struct {
	NopListener

	mu   sync.Mutex
	seen []Registration
	on   func(Registration)
}

func (e *regEvents) RegistrationChanged(r Registration) {
	e.mu.Lock()
	e.seen = append(e.seen, r)
	on := e.on
	e.mu.Unlock()
	if on != nil {
		on(r)
	}
}

func (e *regEvents) last() Registration {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.seen) == 0 {
		return Registration{State: -1}
	}
	return e.seen[len(e.seen)-1]
}

// statusWith answers with the status line and the extra headers.
func statusWith(line string, extra ...string) regStep {
	return func(m message) (string, bool) { return regReply(m, line, extra...), false }
}

// silent answers nothing; the test answers with answerNow, or Timer F fires.
func silent(message) (string, bool) { return "", false }

func register(t *testing.T, phone *Phone) {
	t.Helper()
	if err := phone.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func stateIs(phone *Phone, want RegistrationState) func() bool {
	return func() bool { return phone.Registration().State == want }
}

func TestARefreshGoesOutAtTheTimeOfTS24229(t *testing.T) {
	// 600 s before the end when more than 1200 s were granted, else at half the time (TS 24.229 5.1.1.4.1).
	for _, c := range []struct{ granted, at int }{{60, 30}, {1200, 600}, {1201, 601}, {3600, 3000}} {
		t.Run(fmt.Sprintf("%d s granted", c.granted), func(t *testing.T) {
			p := newSIPPeer(t)
			reg := newRegistrar(t, p, challenge(testNonce(1)), registered(c.granted), challenge(testNonce(2)), renewed(c.granted))
			phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
			register(t, phone)
			at := time.Duration(c.at) * time.Second
			var total time.Duration
			for total < at {
				if n := len(reg.received()); n != 2 {
					t.Fatalf("%d REGISTER after %v, want no refresh yet", n, total)
				}
				total += clock.elapse(t)
			}
			reg.await(3)
			if total != at {
				t.Errorf("the refresh went out after %v, want %v", total, at)
			}
		})
	}
}

func TestARefreshIsChallengedAndRenewsTheRegistration(t *testing.T) {
	p := newSIPPeer(t)
	aka := &fakeAKA{replies: []akaReply{resReply(t)}}
	newRoute := "<sip:orig2@scscf.ims.example;lr>"
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60, testServiceRoute...), challenge(testNonce(2)), func(m message) (string, bool) {
		checkAnswer(t, m, testNonce(2), hx(t, testRES))
		return regReply(m, "200 OK", fmt.Sprintf("Contact: %s;expires=120", m.get("Contact")),
			"P-Associated-URI: <sip:alice2@ims.example>", "Service-Route: "+newRoute), false
	})
	events := &regEvents{}
	cfg := subscriberConfig(p, aka)
	cfg.Listener = events
	phone, clock := phoneWith(t, cfg)
	register(t, phone)
	clock.elapse(t)
	got := reg.await(4)
	first, refresh := got[0], got[2]
	d := digestParams(t, refresh.get("Authorization"))
	if refresh.uri != "sip:"+testDomain || refresh.get("Contact") != first.get("Contact") || refresh.get("Expires") != "600000" ||
		refresh.get("Supported") != "path" || refresh.get("Call-ID") != first.get("Call-ID") || refresh.get("CSeq") != "3 REGISTER" ||
		got[3].get("CSeq") != "4 REGISTER" || viaBranch(refresh) == viaBranch(got[1]) || viaBranch(refresh) == viaBranch(got[3]) {
		t.Errorf("refresh %s %v, want the next REGISTER of the same registration", refresh.uri, refresh.headers)
	}
	if d["nonce"] != "" || d["response"] != "" || d["username"] != testIMPI {
		t.Errorf("refresh Authorization %v, want the empty first form", d)
	}
	eventually(t, "the renewed registration", func() bool { return phone.Registration().Identity == "sip:alice2@ims.example" })
	r := phone.Registration()
	if r.State != Registered || !r.Expires.Equal(clock.now().Add(120*time.Second)) || !slices.Equal(r.ServiceRoute, []string{newRoute}) ||
		!slices.Equal(r.AssociatedURIs, []string{"sip:alice2@ims.example"}) || r.Err != nil || aka.calls() != 2 {
		t.Errorf("registration %+v after %d AKA calls", r, aka.calls())
	}
	eventually(t, "the renewal is told", func() bool { return events.last().Expires.Equal(r.Expires) })
	// The next refresh is due at half of 120 s.
	if w := clock.nextWait(t); w.d != 60*time.Second {
		t.Errorf("next wait %v, want 60 s", w.d)
	}
	dial(t, phone)
	if invite := p.await("INVITE", 1)[0]; invite.get("Route") != newRoute {
		t.Errorf("INVITE with Route %q, want the new Service-Route", invite.get("Route"))
	}
}

// refreshCase is one answer to a refresh and what the phone makes of it.
type refreshCase struct {
	name   string
	steps  []regStep  // after the registration
	aka    []akaReply // after the RES of the registration; nil: RES
	want   RegistrationState
	wait   time.Duration // Recovering: the backoff
	status int           // the Status of Err; 0: not a *RegisterError
	unsent bool          // the refresh cannot be written: a transport error
}

func TestEveryOutcomeOfARefreshIsMapped(t *testing.T) {
	const backoff = 45 * time.Second // the middle of 50 to 100 % of 60 s, after the first failure (RFC 5626 4.5)
	retry := func(line string, wait time.Duration, extra ...string) refreshCase {
		return refreshCase{name: line + " " + strings.Join(extra, " "), steps: []regStep{statusWith(line, extra...)}, want: Recovering, wait: wait, status: atoiOr(line[:3], 0)}
	}
	fatal := func(line string, extra ...string) refreshCase {
		return refreshCase{name: line + " " + strings.Join(extra, " "), steps: []regStep{statusWith(line, extra...)}, want: Failed, status: atoiOr(line[:3], 0)}
	}
	cases := []refreshCase{
		retry("403 Forbidden", backoff),
		retry("408 Request Timeout", backoff),
		retry("480 Temporarily Unavailable", backoff),
		retry("500 Server Internal Error", backoff),
		retry("502 Bad Gateway", backoff),
		retry("503 Service Unavailable", backoff),
		retry("504 Server Time-out", backoff),
		retry("580 Precondition Failure", backoff),
		retry("503 Service Unavailable", 120*time.Second, "Retry-After: 120"),
		retry("503 Service Unavailable", 120*time.Second, "Retry-After: 120;duration=3600"),
		retry("480 Temporarily Unavailable", 300*time.Second, "Retry-After: 300 (lunch)"),
		retry("503 Service Unavailable", 1800*time.Second, "Retry-After: 5000"),
		retry("503 Service Unavailable", backoff, "Retry-After: 10"),
		retry("503 Service Unavailable", backoff, "Retry-After: soon"),
		retry("503 Service Unavailable", backoff, "Retry-After: -5"),
		retry("503 Service Unavailable", backoff, "Retry-After: Fri, 18 Dec 2026 13:00:00 GMT"),
		retry("503 Service Unavailable", backoff, "Retry-After: 99999999999999999999"),
		{name: "403 to the answer", steps: []regStep{challenge(testNonce(2)), status("403 Forbidden")}, want: Recovering, wait: backoff, status: 403},
		fatal("400 Bad Request"),
		fatal("302 Moved Temporarily"),
		fatal("404 Not Found"),
		fatal("420 Bad Extension"),
		fatal("600 Busy Everywhere"),
		fatal("603 Decline", "Retry-After: 60"),
		fatal("423 Interval Too Brief"),
		fatal("423 Interval Too Brief", "Min-Expires: 0"),
		fatal("423 Interval Too Brief", "Min-Expires: 4294967296"),
		fatal("423 Interval Too Brief", "Min-Expires: 300"),
		{name: "423 twice", steps: []regStep{statusWith("423 Interval Too Brief", "Min-Expires: 700000"), statusWith("423 Interval Too Brief", "Min-Expires: 800000")}, want: Failed, status: 423},
		{name: "an unchallenged 200", steps: []regStep{registered(60)}, want: Failed, status: 200},
		{name: "a 200 that grants no time", steps: []regStep{challenge(testNonce(2)), status("200 OK")}, want: Failed, status: 200},
		{name: "a third 401", steps: []regStep{challenge(testNonce(2)), challenge(testNonce(3)), challenge(testNonce(4))}, want: Failed, status: 401},
		{name: "the same nonce again", steps: []regStep{challenge(testNonce(2)), challenge(testNonce(2))}, want: Failed, status: 401},
		{name: "a 401 that is not AKA", steps: []regStep{statusWith("401 Unauthorized", `WWW-Authenticate: Digest realm="x", nonce="abc", algorithm=MD5`)}, want: Failed, status: 401},
		{name: "a 401 to the answer that is a 400", steps: []regStep{challenge(testNonce(2)), status("400 Bad Request")}, want: Failed, status: 400},
		{name: "a wrong MAC", steps: []regStep{challenge(testNonce(2)), registered(60)}, aka: []akaReply{{err: ErrNetworkAuthentication}}, want: Failed},
		{name: "an AKA that fails", steps: []regStep{challenge(testNonce(2))}, aka: []akaReply{{err: errors.New("the card is gone")}}, want: Failed},
		{name: "a transport error", unsent: true, want: Recovering, wait: backoff},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newSIPPeer(t)
			reg := newRegistrar(t, p, append([]regStep{challenge(testNonce(1)), registered(60)}, c.steps...)...)
			aka := &fakeAKA{replies: append([]akaReply{resReply(t)}, c.aka...)}
			if c.aka == nil {
				aka.replies = append(aka.replies, resReply(t))
			}
			phone, clock := registeredPhone(t, p, aka)
			register(t, phone)
			if c.unsent {
				failSends(phone, 1)
			}
			clock.elapse(t)
			if c.want == Recovering {
				if w := clock.nextWait(t); w.d != c.wait {
					t.Errorf("backoff %v, want %v", w.d, c.wait)
				}
			} else {
				eventually(t, "Failed", stateIs(phone, Failed))
				clock.noWait(t)
			}
			r := phone.Registration()
			var cause *RegisterError
			switch {
			case r.State != c.want || r.Err == nil:
				t.Errorf("registration %+v, want %v with a cause", r, c.want)
			case c.status != 0 && (!errors.As(r.Err, &cause) || cause.Status != c.status):
				t.Errorf("cause %v, want a *RegisterError with %d", r.Err, c.status)
			}
			if c.name == "a wrong MAC" && !errors.Is(r.Err, ErrNetworkAuthentication) {
				t.Errorf("cause %v, want ErrNetworkAuthentication", r.Err)
			}
			if c.unsent && !errors.Is(r.Err, errWire) {
				t.Errorf("cause %v, want the transport error", r.Err)
			}
			if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrNotRegistered) {
				t.Errorf("Dial: %v, want ErrNotRegistered", err)
			}
			if c.want == Recovering {
				if err := phone.Register(t.Context()); !errors.Is(err, ErrRegistered) {
					t.Errorf("Register while recovering: %v, want ErrRegistered", err)
				}
			}
			before := len(reg.received())
			if err := phone.Unregister(t.Context()); err != nil {
				t.Errorf("Unregister: %v", err)
			}
			if got := reg.received(); len(got) != before+1 || got[len(got)-1].get("Expires") != "0" {
				t.Errorf("%d REGISTER, want one de-REGISTER after %d", len(got), before)
			}
		})
	}
}

func TestA423IsAnsweredOnceWithMinExpires(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60),
		statusWith("423 Interval Too Brief", "Min-Expires: 700000"), challenge(testNonce(2)), registered(700),
		challenge(testNonce(3)), renewed(700))
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Subscriber.ExpiresSeconds = 3600
	phone, clock := phoneWith(t, cfg)
	register(t, phone)
	clock.elapse(t)
	got := reg.await(5)
	if got[2].get("Expires") != "3600" || got[3].get("Expires") != "700000" || got[4].get("Expires") != "700000" {
		t.Errorf("Expires %s, %s, %s; want the Subscriber's, then Min-Expires", got[2].get("Expires"), got[3].get("Expires"), got[4].get("Expires"))
	}
	eventually(t, "the renewed registration", func() bool { return phone.Registration().Expires.Equal(clock.now().Add(700 * time.Second)) })
	// The next refresh asks for the Min-Expires at once and costs no 423 again.
	for total := time.Duration(0); total < 350*time.Second; {
		total += clock.elapse(t)
	}
	got = reg.await(7)
	if got[5].get("Expires") != "700000" || got[6].get("Expires") != "700000" {
		t.Errorf("the second refresh asked for %s and %s, want the Min-Expires learned", got[5].get("Expires"), got[6].get("Expires"))
	}
	eventually(t, "renewed again", func() bool { return phone.Registration().Expires.Equal(clock.now().Add(700 * time.Second)) })
}

func TestARefusedRefreshIsRecovered(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), challenge(testNonce(2)), status("403 Forbidden"),
		challenge(testNonce(3)), registered(90, testServiceRoute...))
	events := &regEvents{}
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Listener = events
	phone, clock := phoneWith(t, cfg)
	register(t, phone)
	clock.elapse(t)
	if w := clock.nextWait(t); w.d != 45*time.Second {
		t.Fatalf("backoff %v, want 45 s", w.d)
	} else {
		r := phone.Registration()
		if re := asRegisterError(t, r.Err); r.State != Recovering || re.Status != 403 || !r.Expires.Equal(clock.now().Add(30*time.Second)) {
			t.Errorf("registration %+v, want Recovering, the 403 and the old deadline", r)
		}
		eventually(t, "Recovering is told", func() bool { return events.last().State == Recovering })
		if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrNotRegistered) {
			t.Errorf("Dial while recovering: %v, want ErrNotRegistered", err)
		}
		clock.advance(w.d)
		close(w.release)
	}
	reg.await(6)
	eventually(t, "registered again", stateIs(phone, Registered))
	if r := phone.Registration(); r.Err != nil || !r.Expires.Equal(clock.now().Add(90*time.Second)) || !slices.Equal(r.ServiceRoute, testServiceRoute) {
		t.Errorf("registration %+v", r)
	}
	if w := clock.nextWait(t); w.d != 45*time.Second {
		t.Errorf("next wait %v, want half of 90 s", w.d)
	}
	dial(t, phone)
}

func TestRepeatedFailuresOfARefreshEndInFailed(t *testing.T) {
	p := newSIPPeer(t)
	steps := []regStep{challenge(testNonce(1)), registered(60)}
	for range 6 {
		steps = append(steps, status("503 Service Unavailable"))
	}
	reg := newRegistrar(t, p, steps...)
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	register(t, phone)
	clock.elapse(t)
	var waits []time.Duration
	for range 5 {
		waits = append(waits, clock.elapse(t))
	}
	if want := []time.Duration{45 * time.Second, 90 * time.Second, 180 * time.Second, 360 * time.Second, 720 * time.Second}; !slices.Equal(waits, want) {
		t.Errorf("backoffs %v, want %v", waits, want)
	}
	eventually(t, "Failed", stateIs(phone, Failed))
	clock.noWait(t)
	if n := len(reg.received()); n != 8 {
		t.Errorf("%d REGISTER, want 2, the refresh and 5 recovery attempts", n)
	}
}

func TestTheBackoffIsRandomBetweenHalfAndAllOfItsBound(t *testing.T) {
	for _, c := range []struct {
		random float64
		want   time.Duration
	}{{0, 30 * time.Second}, {0.75, 52500 * time.Millisecond}} {
		p := newSIPPeer(t)
		newRegistrar(t, p, challenge(testNonce(1)), registered(60), status("500 Server Internal Error"))
		phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
		phone.random = func() float64 { return c.random }
		register(t, phone)
		clock.elapse(t)
		if w := clock.nextWait(t); w.d != c.want {
			t.Errorf("random %v: backoff %v, want %v", c.random, w.d, c.want)
		}
	}
}

func TestABackwardStepOfTheWallClockDoesNotExtendTheRegistration(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), challenge(testNonce(2)), renewed(60))
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	register(t, phone)
	w := clock.nextWait(t)
	clock.stepWall(-time.Hour)
	clock.advanceMono(61 * time.Second)
	if _, err := phone.Dial(t.Context(), room); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("Dial 61 s after a grant of 60 s, with the wall clock set back: %v, want ErrNotRegistered", err)
	}
	close(w.release)
	reg.await(4)
	eventually(t, "registered again", func() bool {
		r := phone.Registration()
		return r.State == Registered && r.Expires.Equal(clock.now().Add(60*time.Second))
	})
	dial(t, phone)
}

func TestAForwardJumpOfTheWallClockBringsTheRefreshForward(t *testing.T) {
	for _, c := range []struct {
		name string
		jump time.Duration
		dial error
	}{{"past the refresh time", 31 * time.Second, nil}, {"past Expires", 61 * time.Second, ErrNotRegistered}} {
		t.Run(c.name, func(t *testing.T) {
			p := newSIPPeer(t)
			reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), challenge(testNonce(2)), renewed(60))
			phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
			register(t, phone)
			w := clock.nextWait(t)
			clock.stepWall(c.jump) // the device slept; the monotonic reading did not move
			if c.dial != nil {
				if _, err := phone.Dial(t.Context(), room); !errors.Is(err, c.dial) {
					t.Errorf("Dial: %v, want %v", err, c.dial)
				}
			}
			close(w.release) // the tick ends before the refresh time on the monotonic clock
			reg.await(4)
			eventually(t, "registered again", func() bool { return phone.Registration().Expires.Equal(clock.now().Add(60 * time.Second)) })
			dial(t, phone)
		})
	}
}

func TestDialWorksDuringARefresh(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), silent, renewed(60))
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	register(t, phone)
	clock.elapse(t)
	refresh := reg.await(3)[2]
	call := dial(t, phone)
	reg.answerNow(p, refresh, regReply(refresh, "401 Unauthorized", wwwAKA(testNonce(2), "")))
	reg.await(4)
	eventually(t, "registered again", func() bool { return phone.Registration().Expires.Equal(clock.now().Add(60 * time.Second)) })
	select {
	case <-call.Done():
		t.Fatalf("the call ended with the refresh: %v", call.Err())
	default:
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestACallOutlivesARefreshWithoutAnswer(t *testing.T) {
	p := newSIPPeer(t)
	newRegistrar(t, p, challenge(testNonce(1)), registered(60), silent)
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	register(t, phone)
	call := dial(t, phone)
	clock.elapse(t)
	w := clock.nextWait(t) // after Timer F (1.28 s)
	defer close(w.release)
	r := phone.Registration()
	if re := asRegisterError(t, r.Err); r.State != Recovering || !re.Unknown {
		t.Errorf("registration %+v, want Recovering with an unknown outcome", r)
	}
	select {
	case <-call.Done():
		t.Fatalf("the call ended with Timer F of the refresh: %v", call.Err())
	default:
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestUnregisterAndCloseStopTheUpkeep(t *testing.T) {
	for _, during := range []string{"a refresh", "a backoff"} {
		for _, op := range []string{"Unregister", "Close"} {
			t.Run(op+" during "+during, func(t *testing.T) {
				p := newSIPPeer(t)
				step := silent
				if during == "a backoff" {
					step = status("503 Service Unavailable")
				}
				reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), step)
				before := runtime.NumGoroutine()
				events := &regEvents{}
				cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
				cfg.Listener = events
				phone, clock := phoneWith(t, cfg)
				register(t, phone)
				clock.elapse(t)
				reg.await(3)
				if during == "a backoff" {
					clock.nextWait(t)
				}
				var err error
				if op == "Unregister" {
					err = phone.Unregister(t.Context())
				} else {
					err = phone.Close()
				}
				if err != nil {
					t.Fatal(err)
				}
				got := reg.received()
				if len(got) != 4 || got[3].get("Expires") != "0" || got[3].get("CSeq") != "4 REGISTER" {
					t.Errorf("%d REGISTER, want the de-REGISTER after the refresh", len(got))
				}
				if r := phone.Registration(); r.State != Unregistered || r.Err != nil || linkOf(phone) != nil {
					t.Errorf("registration %+v, want Unregistered and the socket released", r)
				}
				eventually(t, "Unregistered is told", func() bool { return events.last().State == Unregistered })
				eventually(t, "the goroutines of the phone have ended", func() bool { return runtime.NumGoroutine() <= before })
				clock.noWait(t)
			})
		}
	}
}

func TestAListenerMayUnregisterAndCloseFromItsCallback(t *testing.T) {
	for _, c := range []struct {
		state RegistrationState
		step  regStep
	}{{Failed, status("404 Not Found")}, {Recovering, status("503 Service Unavailable")}} {
		t.Run(c.state.String(), func(t *testing.T) {
			p := newSIPPeer(t)
			reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), c.step)
			before := runtime.NumGoroutine()
			events := &regEvents{}
			cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
			cfg.Listener = events
			phone, clock := phoneWith(t, cfg)
			done := make(chan error, 1)
			var once sync.Once
			events.on = func(r Registration) {
				if r.State == c.state {
					once.Do(func() { done <- errors.Join(phone.Unregister(context.Background()), phone.Close()) })
				}
			}
			register(t, phone)
			clock.elapse(t)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Unregister and Close from the callback did not return")
			}
			if got := reg.received(); len(got) != 4 || got[3].get("Expires") != "0" {
				t.Errorf("%d REGISTER, want a de-REGISTER last", len(got))
			}
			eventually(t, "Unregistered is told", func() bool { return events.last().State == Unregistered })
			eventually(t, "the goroutines of the phone have ended", func() bool { return runtime.NumGoroutine() <= before })
		})
	}
}

func TestNoSecretOfARefreshReachesTheLogOrTheCause(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), challenge(testNonce(2)), status("403 Forbidden"))
	logs := &logBuffer{}
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	phone, clock := phoneWith(t, cfg)
	register(t, phone)
	clock.elapse(t)
	clock.nextWait(t)
	got := reg.await(4)
	cause := phone.Registration().Err
	if cause == nil {
		t.Fatal("no cause of Recovering")
	}
	text := logs.String() + "\n" + cause.Error() + fmt.Sprintf("%+v", phone.Registration())
	if !strings.Contains(text, "refresh") {
		t.Fatalf("the log says nothing of the refresh: %q", text)
	}
	secrets := map[string]string{
		"RES": testRES, "the first nonce": testNonce(1), "the second nonce": testNonce(2),
		"the first response":  digestParams(t, got[1].get("Authorization"))["response"],
		"the second response": digestParams(t, got[3].get("Authorization"))["response"],
		"Authorization":       "Authorization", "WWW-Authenticate": "WWW-Authenticate",
	}
	for name, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Errorf("%s reached the log or the cause", name)
		}
	}
}

// renewed answers a refresh with the 200 of a registration granted for expires seconds.
func renewed(expires int) regStep { return registered(expires) }

// errWire is the transport error of the tests: the REGISTER could not be written.
var errWire = errors.New("the wire is cut")

// failSends makes the next n REGISTER of phone fail with errWire before they are written, as when the socket cannot send; n < 0:
// every one. It is called before the upkeep reads it: before Register, or while the upkeep waits for the test clock.
func failSends(phone *Phone, n int) {
	var mu sync.Mutex
	send := phone.sendRegister
	phone.sendRegister = func(ctx context.Context, l *link, req *sip.Request) (*sip.ClientTx, error) {
		mu.Lock()
		fail := n != 0
		if n > 0 {
			n--
		}
		mu.Unlock()
		if fail {
			return nil, errWire
		}
		return send(ctx, l, req)
	}
}

func TestARefreshThatCouldNotBeSentIsRecovered(t *testing.T) {
	// A transport error counts as a 503 (RFC 3261 8.1.3.1), and a 503 to a refresh is retried after a backoff.
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60), challenge(testNonce(2)), registered(90))
	logs := &logBuffer{}
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	phone, clock := phoneWith(t, cfg)
	register(t, phone)
	failSends(phone, 1)
	clock.elapse(t)
	w := clock.nextWait(t)
	if w.d != 45*time.Second {
		t.Errorf("backoff %v, want 45 s", w.d)
	}
	r := phone.Registration()
	if r.State != Recovering || !errors.Is(r.Err, errWire) || !errors.Is(r.Err, errSend) || len(reg.received()) != 2 {
		t.Errorf("registration %+v after %d REGISTER, want Recovering with the send failure and nothing sent", r, len(reg.received()))
	}
	clock.advance(w.d)
	close(w.release)
	got := reg.await(4)
	eventually(t, "registered again", func() bool {
		r := phone.Registration()
		return r.State == Registered && r.Expires.Equal(clock.now().Add(90*time.Second))
	})
	text := logs.String() + "\n" + r.Err.Error()
	if !strings.Contains(text, "the wire is cut") {
		t.Fatalf("the log says nothing of the send failure: %q", text)
	}
	secrets := map[string]string{
		"RES": testRES, "the first nonce": testNonce(1), "the second nonce": testNonce(2),
		"the first response":  digestParams(t, got[1].get("Authorization"))["response"],
		"the second response": digestParams(t, got[3].get("Authorization"))["response"],
		"Authorization":       "Authorization",
	}
	for name, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Errorf("%s reached the log or the cause", name)
		}
	}
}

func TestARefreshThatCannotBeSentEndsInFailed(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(60))
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	register(t, phone)
	failSends(phone, -1)
	clock.elapse(t)
	var waits []time.Duration
	for range 5 {
		waits = append(waits, clock.elapse(t))
	}
	if want := []time.Duration{45 * time.Second, 90 * time.Second, 180 * time.Second, 360 * time.Second, 720 * time.Second}; !slices.Equal(waits, want) {
		t.Errorf("backoffs %v, want %v", waits, want)
	}
	eventually(t, "Failed", stateIs(phone, Failed))
	clock.noWait(t)
	if r := phone.Registration(); !errors.Is(r.Err, errWire) {
		t.Errorf("registration %+v, want Failed with the send failure", r)
	}
	if n := len(reg.received()); n != 2 {
		t.Errorf("%d REGISTER reached the registrar, want the 2 of Register", n)
	}
}

func TestARegisterOrUnregisterThatCouldNotBeSentFails(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p)
	phone, clock := registeredPhone(t, p, &fakeAKA{replies: []akaReply{resReply(t)}})
	failSends(phone, 2)
	for _, op := range []struct {
		name string
		do   func(context.Context) error
	}{{"Register", phone.Register}, {"Unregister", phone.Unregister}} {
		err := op.do(t.Context())
		var re *RegisterError
		if !errors.Is(err, errWire) || errors.As(err, &re) || err.Error() != "softphone: send SIP: the wire is cut" {
			t.Errorf("%s: %v (%T), want the send failure, not a *RegisterError", op.name, err, err)
		}
		if r := phone.Registration(); r.State != Failed || !errors.Is(r.Err, errWire) {
			t.Errorf("after %s: registration %+v, want Failed with the send failure", op.name, r)
		}
	}
	clock.noWait(t)
	if n := len(reg.received()); n != 0 {
		t.Errorf("%d REGISTER reached the registrar", n)
	}
}

func TestA423ToRegisterIsAnsweredOnceAndItsMinExpiresKeptUntilTheNextRegister(t *testing.T) {
	// TS 24.229 5.1.1.2.1: on a 423 the UE shall send another REGISTER with at least the Min-Expires.
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, statusWith("423 Interval Too Brief", "Min-Expires: 7200"), challenge(testNonce(1)), registered(7200),
		challenge(testNonce(2)), renewed(7200), deregisterOrRefuse, challenge(testNonce(3)), registered(3600))
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.Subscriber.ExpiresSeconds = 3600
	phone, clock := phoneWith(t, cfg)
	register(t, phone)
	for total := time.Duration(0); total < 6600*time.Second; {
		total += clock.elapse(t)
	}
	reg.await(5)
	eventually(t, "the renewed registration", func() bool { return phone.Registration().Expires.Equal(clock.now().Add(7200 * time.Second)) })
	if err := phone.Unregister(t.Context()); err != nil {
		t.Fatal(err)
	}
	register(t, phone)
	got := reg.received()
	var expires []string
	for _, m := range got {
		expires = append(expires, m.get("Expires"))
	}
	if want := []string{"3600", "7200", "7200", "7200", "7200", "0", "3600", "3600"}; !slices.Equal(expires, want) {
		t.Errorf("Expires %v, want %v: the Subscriber's, Min-Expires until Unregister, then the Subscriber's again", expires, want)
	}
}
