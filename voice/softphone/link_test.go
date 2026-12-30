// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// TestALinkThatIsHeldOutlivesTheCall holds the link of the phone as a second holder, so that it stays open when a call ends. The
// call is still torn down at once, the next call goes out from the same socket, and a late 2xx of the call before is dropped.
func TestALinkThatIsHeldOutlivesTheCall(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	held, err := phone.hold()
	if err != nil {
		t.Fatal(err)
	}
	released := false
	t.Cleanup(func() {
		if !released {
			phone.release(held)
		}
	})

	first := dial(t, phone)
	firstInvite := p.await("INVITE", 1)[0]
	p.await("ACK", 1)
	firstSource := sourceOf(p)
	began := time.Now()
	if err := first.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Timer M of the INVITE transaction is 64*T1, 1.28 s in the tests: the call ends its own transactions instead of waiting.
	if took := time.Since(began); took > 500*time.Millisecond {
		t.Errorf("the hang-up took %v while the link stayed open, want well under Timer M (1.28 s)", took)
	}

	// No call is current: the link answers requests by itself.
	for method, want := range map[string]string{"OPTIONS": "SIP/2.0 200 ", "BYE": "SIP/2.0 481 ", "INVITE": "SIP/2.0 488 "} {
		if got := askLink(t, firstSource, method, first.ID()); !strings.HasPrefix(got, want) {
			t.Errorf("%s between calls: %q, want %s", method, got, want)
		}
	}

	next := &recorder{}
	phone.cfg.Listener = next
	second := dial(t, phone)
	p.await("INVITE", 2)
	p.await("ACK", 2)
	if got := sourceOf(p); got != firstSource {
		t.Errorf("the next call came from %v, want the socket of the call before, %v", got, firstSource)
	}

	// The far end repeats the 2xx of the first call while the second lasts: it is dropped, with no ACK and no BYE.
	acks, byes := len(p.received("ACK")), len(p.received("BYE"))
	p.answer(firstInvite, "200 OK")
	time.Sleep(400 * time.Millisecond) // longer than T2 (160 ms), the longest interval at which a far end repeats its 2xx
	if len(p.received("ACK")) != acks || len(p.received("BYE")) != byes {
		t.Errorf("ACK %d to %d, BYE %d to %d; want the late 2xx of the call before dropped", acks, len(p.received("ACK")), byes, len(p.received("BYE")))
	}
	next.mu.Lock()
	answered := next.answered
	next.mu.Unlock()
	if answered != 1 {
		t.Errorf("the next call was answered %d times, want 1", answered)
	}
	select {
	case <-second.Done():
		t.Fatalf("the next call ended: %v", second.Err())
	default:
	}
	if err := second.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}

	// The last holder closes the socket.
	released = true
	phone.release(held)
	phone.mu.Lock()
	open := phone.link
	phone.mu.Unlock()
	if open != nil {
		t.Error("the link stayed open after its last holder released it")
	}
	if conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(firstSource)); err != nil {
		t.Errorf("the SIP address is still bound after the last release: %v", err)
	} else {
		_ = conn.Close()
	}
}

// sourceOf returns the address of the last request that the far end received.
func sourceOf(p *sipPeer) netip.AddrPort {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.from
}

// askLink sends a request with the Call-ID to the SIP socket of the phone and returns the answer.
func askLink(t *testing.T, to netip.AddrPort, method, callID string) string {
	t.Helper()
	probe := loopback(t)
	text := fmt.Sprintf("%s sip:lab@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP a;branch=z9hG4bKlink%s\r\nFrom: <sip:room@x>;tag=far\r\nTo: <sip:alice@x>\r\nCall-ID: %s\r\nCSeq: 7 %s\r\nContent-Length: 0\r\n\r\n", method, method, callID, method)
	if _, err := probe.WriteToUDPAddrPort([]byte(text), to); err != nil {
		t.Fatal(err)
	}
	_ = probe.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 4096)
	n, err := probe.Read(buf)
	if err != nil {
		t.Fatalf("%s: no answer: %v", method, err)
	}
	return string(buf[:n])
}
