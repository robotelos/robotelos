// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const arrival = 10 * time.Second // the longest wait for a packet that must come

// recorder is an Observer for a server that runs in another goroutine.
type recorder struct {
	mu     sync.Mutex
	events []Event
	seen   chan Event
}

func newRecorder() *recorder { return &recorder{seen: make(chan Event, 100)} }

func (r *recorder) Message(ev Event) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
	r.seen <- ev
}
func (r *recorder) ReadError() {}

func (r *recorder) next(t *testing.T) Event {
	t.Helper()
	select {
	case ev := <-r.seen:
		return ev
	case <-time.After(arrival):
		t.Fatal("the server handled no packet")
		return Event{}
	}
}

func listenOn(t *testing.T, network, address string) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP(network, net.UDPAddrFromAddrPort(netip.MustParseAddrPort(address)))
	if err != nil {
		if strings.HasPrefix(address, "127.0.0.1:") {
			t.Fatal(err)
		}
		t.Skipf("no socket on %s, which not every system offers: %v", address, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func boundTo(conn *net.UDPConn) netip.AddrPort {
	return conn.LocalAddr().(*net.UDPAddr).AddrPort()
}

// serve starts the server on conn and stops it at the end of the test.
func serve(t *testing.T, cfg Config, conn *net.UDPConn) *recorder {
	t.Helper()
	rec := newRecorder()
	done := make(chan error, 1)
	go func() { done <- New(cfg, conn, rec).Serve() }()
	t.Cleanup(func() {
		_ = conn.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve after close: %v", err)
			}
		case <-time.After(arrival):
			t.Error("Serve did not return after the socket was closed")
		}
	})
	return rec
}

func receive(t *testing.T, conn *net.UDPConn) (string, netip.AddrPort) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(arrival)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 65535)
	n, from, err := conn.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatalf("nothing arrived: %v", err)
	}
	return string(buf[:n]), from
}

// nothingWaits proves that conn got no packet: a packet sent to it now is the first it reads.
func nothingWaits(t *testing.T, conn *net.UDPConn) {
	t.Helper()
	send(t, conn, "marker", boundTo(conn))
	if got, _ := receive(t, conn); got != "marker" {
		t.Errorf("an unexpected packet arrived: %q", got)
	}
}

func send(t *testing.T, conn *net.UDPConn, packet string, to netip.AddrPort) {
	t.Helper()
	if _, err := conn.WriteToUDPAddrPort([]byte(packet), to); err != nil {
		t.Fatal(err)
	}
}

func port(a netip.AddrPort) string { return strconv.Itoa(int(a.Port())) }

// setup is a call setup as the core server at the address core sends it.
func setup(as, core netip.AddrPort, coreName string) string {
	routes := "Route: <sip:as.ims.example:" + port(as) + ";lr>\r\nRoute: <sip:mark@" + coreName + ":" + port(core) + ";lr>\r\n"
	return request("INVITE", "sip:b@ims.example", routes+"Max-Forwards: 10\r\n")
}

func TestACallSetupAndItsAnswerOverUDP(t *testing.T) {
	as, core := listenOn(t, "udp4", "127.0.0.1:0"), listenOn(t, "udp4", "127.0.0.1:0")
	rec := serve(t, Config{Host: asHost, Listen: boundTo(as), Peers: []Peer{{"scscf", boundTo(core)}}}, as)

	send(t, core, setup(boundTo(as), boundTo(core), "scscf"), boundTo(as))
	got, from := receive(t, core)
	vias := headerLines(got, "Via")
	if from != boundTo(as) || len(vias) != 2 || len(headerLines(got, "Route")) != 1 {
		t.Fatalf("call setup came back from %v as %q", from, got)
	}
	if ev := rec.next(t); ev.Result != ForwardedRequest {
		t.Errorf("event %+v", ev)
	}
	send(t, core, "SIP/2.0 200 OK\r\nVia: "+vias[0]+"\r\nVia: "+vias[1]+"\r\nCSeq: 7 INVITE\r\nContent-Length: 0\r\n\r\n", boundTo(as))
	got, _ = receive(t, core)
	if rest := headerLines(got, "Via"); !strings.HasPrefix(got, "SIP/2.0 200 OK\r\n") || len(rest) != 1 || rest[0] != vias[1] {
		t.Errorf("answer came back as %q", got)
	}
}

// The core may send from another port than the one it listens on. The answer goes to the configured address.
func TestWeSendToTheConfiguredAddressOnly(t *testing.T) {
	as, core, otherPort := listenOn(t, "udp4", "127.0.0.1:0"), listenOn(t, "udp4", "127.0.0.1:0"), listenOn(t, "udp4", "127.0.0.1:0")
	serve(t, Config{Host: asHost, Listen: boundTo(as), Peers: []Peer{{"scscf", boundTo(core)}}}, as)
	send(t, otherPort, setup(boundTo(as), boundTo(core), "scscf"), boundTo(as))
	if got, _ := receive(t, core); !strings.HasPrefix(got, "INVITE ") {
		t.Errorf("the configured address got %q", got)
	}
	nothingWaits(t, otherPort)
}

func TestAnUntrustedSenderGetsNoAnswerOverUDP(t *testing.T) {
	as, core, stranger := listenOn(t, "udp4", "127.0.0.1:0"), listenOn(t, "udp4", "127.0.0.2:0"), listenOn(t, "udp4", "127.0.0.1:0")
	rec := serve(t, Config{Host: asHost, Listen: boundTo(as), Peers: []Peer{{"scscf", boundTo(core)}}}, as)
	for _, packet := range []string{
		setup(boundTo(as), boundTo(core), "scscf"),
		request("OPTIONS", "sip:as.ims.example:"+port(boundTo(as)), ""),
	} {
		send(t, stranger, packet, boundTo(as))
		if ev := rec.next(t); ev.Result != DroppedUntrusted {
			t.Errorf("event %+v, want it dropped", ev)
		}
	}
	nothingWaits(t, stranger)
	nothingWaits(t, core)
}

func TestTwoCoreServersDoNotMixOverUDP(t *testing.T) {
	as, first, second := listenOn(t, "udp4", "127.0.0.1:0"), listenOn(t, "udp4", "127.0.0.2:0"), listenOn(t, "udp4", "127.0.0.3:0")
	serve(t, Config{Host: asHost, Listen: boundTo(as), Peers: []Peer{{"one", boundTo(first)}, {"two", boundTo(second)}}}, as)
	for name, conn := range map[string]*net.UDPConn{"one": first, "two": second} {
		send(t, conn, setup(boundTo(as), boundTo(conn), name), boundTo(as))
		if got, _ := receive(t, conn); !strings.Contains(got, "<sip:mark@"+name+":") {
			t.Errorf("core server %s got %q", name, got)
		}
	}
	nothingWaits(t, first)
	nothingWaits(t, second)
}

// A listener for all addresses sees an IPv4 sender in IPv6 form.
func TestAnIPv4CoreServerOnAnIPv6Listener(t *testing.T) {
	as, core := listenOn(t, "udp", "[::]:0"), listenOn(t, "udp4", "127.0.0.1:0")
	serve(t, Config{Host: asHost, Listen: boundTo(as), Peers: []Peer{{"scscf", boundTo(core)}}}, as)
	to := netip.AddrPortFrom(addr("127.0.0.1"), boundTo(as).Port())
	send(t, core, request("OPTIONS", "sip:127.0.0.1:"+port(to), ""), to)
	if got, _ := receive(t, core); !strings.HasPrefix(got, "SIP/2.0 200 ") {
		t.Errorf("got %q", got)
	}
}

// scriptedConn replaces the socket: each read takes one step, and after the last the socket is closed.
type scriptedConn struct {
	reads    []scriptedRead
	next     int
	writeErr error
	written  int
}

type scriptedRead struct {
	packet string
	err    error
}

func (c *scriptedConn) ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error) {
	if c.next == len(c.reads) {
		return 0, netip.AddrPort{}, net.ErrClosed
	}
	r := c.reads[c.next]
	c.next++
	return copy(b, r.packet), netip.AddrPortFrom(addr(firstIP), 6060), r.err
}

func (c *scriptedConn) WriteToUDPAddrPort(b []byte, _ netip.AddrPort) (int, error) {
	c.written++
	return len(b), c.writeErr
}

var errSocket = errors.New("socket is broken")

func failures(n int) []scriptedRead {
	out := make([]scriptedRead, n)
	for i := range out {
		out[i].err = errSocket
	}
	return out
}

func TestTenReadErrorsInARowEndServe(t *testing.T) {
	conn := &scriptedConn{reads: failures(11)}
	seen := &events{}
	if err := New(testConfig(), conn, seen).Serve(); !errors.Is(err, errSocket) {
		t.Errorf("Serve returned %v, want the read error", err)
	}
	if conn.next != 10 || seen.readErrors != 10 {
		t.Errorf("%d reads, %d counted, want 10", conn.next, seen.readErrors)
	}
}

func TestAPacketBetweenReadErrorsStartsTheCountAgain(t *testing.T) {
	reads := append(failures(9), scriptedRead{packet: routed("INVITE")})
	conn := &scriptedConn{reads: append(reads, failures(9)...)}
	seen := &events{}
	if err := New(testConfig(), conn, seen).Serve(); err != nil {
		t.Errorf("Serve returned %v", err)
	}
	if seen.readErrors != 18 || len(seen.messages) != 1 || seen.messages[0].Result != ForwardedRequest {
		t.Errorf("%d read errors, messages %+v", seen.readErrors, seen.messages)
	}
}

func TestAFailedSendIsCountedAndTheServerGoesOn(t *testing.T) {
	conn := &scriptedConn{writeErr: errSocket, reads: []scriptedRead{
		{packet: routed("INVITE")}, {packet: request("INVITE", "sip:b@ims.example", "")}, {packet: "not SIP"},
	}}
	seen := &events{}
	if err := New(testConfig(), conn, seen).Serve(); err != nil {
		t.Errorf("Serve returned %v", err)
	}
	want := []Event{{SendFailed, DirectionUnknown, "INVITE"}, {SendFailed, DirectionUnknown, "INVITE"}, {DroppedMalformed, DirectionUnknown, "unknown"}}
	if len(seen.messages) != 3 || seen.messages[0] != want[0] || seen.messages[1] != want[1] || seen.messages[2] != want[2] {
		t.Errorf("events %+v, want %+v", seen.messages, want)
	}
	// No second attempt and no answer about the failure: it would take the same way.
	if conn.written != 2 {
		t.Errorf("%d sends, want 2", conn.written)
	}
}
