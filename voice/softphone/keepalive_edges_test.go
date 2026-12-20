// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
)

func TestAResponseWithoutAViaHasNoFlowTerms(t *testing.T) {
	res := sip.NewResponse(200, "OK")
	if got := flowOf(res); got != (flowTerms{}) {
		t.Errorf("flowOf = %+v, want the zero terms: no keep and no mapping", got)
	}
	if got := viaMapping(nil); got.IsValid() {
		t.Errorf("viaMapping(nil) = %v, want an invalid address", got)
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// xorValue writes the value of an XOR-MAPPED-ADDRESS of family for ip and port, apart from the codec of the phone.
func xorValue(family byte, ip []byte, port uint16, id [12]byte) []byte {
	key := append([]byte{0x21, 0x12, 0xA4, 0x42}, id[:]...)
	v := []byte{0, family, byte(port>>8) ^ 0x21, byte(port) ^ 0x12}
	for i, b := range ip {
		v = append(v, b^key[i])
	}
	return v
}

func TestXORMappedAddressIsReadPerRFC5389AndRFC5769(t *testing.T) {
	var id [12]byte
	copy(id[:], mustHex(t, "b7e7a701bc34d686fa87dfae")) // the transaction ID of RFC 5769 2.2 and 2.3
	mapped6 := netip.MustParseAddrPort("[2001:db8:1234:5678:11:2233:4455:6677]:32853")
	mapped4in6 := netip.AddrPortFrom(netip.MustParseAddr("::ffff:192.0.2.1"), 32853).Addr().As16()
	for _, c := range []struct {
		name  string
		value []byte
		want  netip.AddrPort
	}{
		{"IPv4 of RFC 5769 2.2", mustHex(t, "0001a147e112a643"), netip.MustParseAddrPort("192.0.2.1:32853")},
		{"IPv6 of RFC 5769 2.3", mustHex(t, "0002a1470113a9faa5d3f179bc25f4b5bed2b9d9"), mapped6},
		{"IPv4-mapped IPv6 comes out unmapped", xorValue(2, mapped4in6[:], 32853, id), netip.MustParseAddrPort("192.0.2.1:32853")},
		{"less than a header", []byte{0, 1, 0xA1}, netip.AddrPort{}},
		{"empty", nil, netip.AddrPort{}},
		{"IPv4 family with an IPv6 length", mustHex(t, "0001a1470113a9faa5d3f179bc25f4b5bed2b9d9"), netip.AddrPort{}},
		{"IPv6 family with an IPv4 length", mustHex(t, "0002a147e112a643"), netip.AddrPort{}},
		{"unknown family", mustHex(t, "0003a147e112a643"), netip.AddrPort{}},
		{"IPv4 value too long", mustHex(t, "0001a147e112a64300"), netip.AddrPort{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := xorMapped(c.value, id); got != c.want {
				t.Errorf("xorMapped = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAStunProbeOnAClosedSocketFailsTheFlowAtOnce(t *testing.T) {
	peer := newSIPPeer(t)
	phone, _ := registeredPhone(t, peer, &fakeAKA{})
	var waited atomic.Bool
	phone.keepWait = func(_ context.Context, _ time.Duration) error {
		waited.Store(true)
		return errors.New("the probe must not wait")
	}
	conn := loopback(t)
	l := &link{conn: conn, proxy: unmapped(phone.cfg.Proxy)}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	mapped, reason := phone.stunProbe(t.Context(), l)
	if reason != flowLost || mapped.IsValid() {
		t.Errorf("stunProbe = %v, %q, want no address and %q", mapped, reason, flowLost)
	}
	if waited.Load() {
		t.Error("the probe waited for a retransmission although the send failed")
	}
	l.mu.Lock()
	left := l.stun
	l.mu.Unlock()
	if left != nil {
		t.Error("the outstanding request was not cleared")
	}
}

func TestTheFirstProbeSetsTheBaselineWhenTheRegistrationHadNoMapping(t *testing.T) {
	noMapping := func(m message) (string, bool) { return registered(3600)(withVia(m, "30", 0)) }
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), noMapping, challenge(testNonce(2)), func(m message) (string, bool) { return noMapping(m) })
	var replies atomic.Int32
	r.p.onStun(func(p *sipPeer, req []byte, from netip.AddrPort) {
		mapped := from
		if replies.Add(1) > 1 {
			mapped = netip.AddrPortFrom(from.Addr(), from.Port()+1) // the second answer shows another address
		}
		_, _ = p.sip.WriteToUDPAddrPort(bindingReply(testBindingSuccess, req[8:20], mapped), from)
	})
	r.keepClock.elapse(t) // the first interval; the first probe passes and sets the baseline
	eventually(t, "the first answer", func() bool { return replies.Load() == 1 })
	if n := len(r.reg.received()); n != 2 {
		t.Fatalf("%d REGISTER after the first probe, want 2: it only sets the baseline", n)
	}
	for { // the next interval, past the retransmission timer of the probe
		if w := r.keepClock.nextWait(t); w.d >= time.Second {
			r.keepClock.advance(w.d)
			close(w.release)
			break
		}
	}
	r.recovered()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.at {
		var fe *FlowError
		if s.State == Recovering && errors.As(s.Err, &fe) {
			if fe.Reason != flowMoved {
				t.Errorf("reason %q, want %q", fe.Reason, flowMoved)
			}
			return
		}
	}
	t.Error("no Recovering registration with a FlowError")
}

func TestAFlowFailureAfterTheUpkeepWasStoppedChangesNoRegistration(t *testing.T) {
	r := newKeepRig(t, 0.5, 0, challenge(testNonce(1)), registered(3600))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for flow := 1; flow <= 2; flow++ {
		if end := r.phone.flowFailed(ctx, nil, nil, nil, nil, flow, &FlowError{Reason: flowLost}); !end {
			t.Errorf("flow %d: the upkeep goes on although it was stopped", flow)
		}
		if s := r.phone.Registration(); s.State != Registered || s.Err != nil {
			t.Errorf("flow %d: registration %v with %v, want it left Registered", flow, s.State, s.Err)
		}
	}
}

func TestClearingAFlowFailureWhoseWakeWasTakenDoesNotBlock(t *testing.T) {
	w := newRegWatch("u")
	w.flowFailed("lost")
	<-w.wake // the upkeep took the wake but not the outcome
	done := make(chan struct{})
	go func() { defer close(done); w.clearFlow() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("clearFlow blocks on an empty wake")
	}
	if o, _ := w.takeOutcome(); o.kind != outcomeNone {
		t.Errorf("outcome %v, want the flow failure cleared", o)
	}
}
