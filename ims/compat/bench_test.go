// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compat

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	// markerWait is for one marker or end message. No case judges speed, so it is long enough for a very busy machine.
	markerWait = 30 * time.Second
	// lookWait is short, because a message that is late by more is reported as not there, and both are errors.
	lookWait = time.Second
	// grace is the time after the marker in which a message that a wrong server sends late is still seen.
	grace     = 100 * time.Millisecond
	maxPacket = 65535

	ownHost = "as.example.com"
)

// role names a peer. The order is the order in an observation.
type role int

const (
	sender role = iota
	core
	other
)

func (r role) String() string { return [...]string{"sender", "core", "other"}[r] }

// bench is a server under test with the three peers around it. Its cases run one after the other.
type bench struct {
	server netip.AddrPort
	conns  [3]*net.UDPConn
	// wait is the longest time for each awaited message, and look the time after it that tells a late message from one
	// that is not there.
	wait, look time.Duration
}

// newBench opens the peers. The caller sets server.
func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{wait: markerWait, look: lookWait}
	for r := range b.conns {
		b.conns[r] = listenLoopback(t)
	}
	t.Cleanup(func() {
		for _, conn := range b.conns {
			_ = conn.Close()
		}
	})
	return b
}

func listenLoopback(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func portOf(conn *net.UDPConn) netip.AddrPort {
	return netip.MustParseAddrPort(conn.LocalAddr().String())
}

// address is the host and port of a peer as it stands in a message.
func (b *bench) address(r role) string { return portOf(b.conns[r]).String() }

// ownAddress is the host and port of the server as it stands in a message.
func (b *bench) ownAddress() string { return ownHost + ":" + strconv.Itoa(int(b.server.Port())) }

// uri is a phone number at a peer.
func (b *bench) uri(r role) string { return "sip:+15550123@" + b.address(r) }

func (b *bench) ownRoute() string { return "<sip:" + b.ownAddress() + ";lr>" }

func (b *bench) coreRoute() string { return "<sip:mark-1@" + b.address(core) + ";lr>" }

// tokens makes every sent message different from all others of this test process.
var tokens atomic.Int64

func newToken() string { return "token-" + strconv.FormatInt(tokens.Add(1), 10) }

// newMessage returns a message with the headers that every message needs. Each Via address becomes one entry.
func newMessage(start, method, token string, vias []string, extra []header, body string) message {
	m := message{start: start, body: body}
	to := "<sip:+15550123@example.com>"
	if m.status() != 0 {
		to += ";tag=callee"
	}
	for i, address := range vias {
		m.headers = append(m.headers, header{"Via", fmt.Sprintf("SIP/2.0/UDP %s;branch=z9hG4bK-%s-%d", address, token, i)})
	}
	m.headers = append(m.headers, extra...)
	m.headers = append(m.headers,
		header{"From", "<sip:+15550100@example.com>;tag=caller"}, header{"To", to},
		header{"Call-ID", token}, header{"CSeq", "1 " + method}, header{"Content-Length", strconv.Itoa(len(body))})
	return m
}

// invite sends an INVITE with these extra headers and returns what arrives.
func (b *bench) invite(ctx context.Context, from role, uri string, extra []header, body string) ([]arrival, error) {
	token := newToken()
	return b.exchange(ctx, from, token, newMessage("INVITE "+uri+" SIP/2.0", "INVITE", token, []string{b.address(from)}, extra, body))
}

// respond sends a 200 to an INVITE with one Via entry per address and returns what arrives.
func (b *bench) respond(ctx context.Context, from role, vias []string, extra []header, body string) ([]arrival, error) {
	token := newToken()
	return b.exchange(ctx, from, token, newMessage("SIP/2.0 200 OK", "INVITE", token, vias, extra, body))
}

// arrival is a message that a peer received because of the message under test.
type arrival struct {
	at role
	message
	// sent is the message under test.
	sent message
}

// isAnswer reports whether the server answered a request and did not forward it.
func (a arrival) isAnswer() bool { return a.sent.method() != "" && a.status() != 0 }

// changed names the first part that makes a forwarded message another message than the one sent, or an answer the
// answer to another request. It is "" if there is none.
func (a arrival) changed() string {
	same := []string{"From", "To", "Call-ID", "CSeq"}
	got := a.message
	if a.isAnswer() {
		same = append(same, "Via")
		// An answer adds a tag to a To that has none. Only a 100 may leave it out (RFC 3261 section 8.2.6.2).
		to, sent := got.values("To"), a.sent.values("To")
		if !strings.Contains(sent[0], ";tag=") {
			if slices.Equal(to, sent) && a.status() != 100 {
				return "to-header"
			}
			if len(to) == 1 {
				params, tagged := strings.CutPrefix(to[0], sent[0]+";tag=")
				if tag, _, _ := strings.Cut(params, ";"); tagged && tag != "" {
					got = got.with("To", sent...)
				}
			}
		}
	} else if got.start != a.sent.start {
		return "start-line"
	}
	for _, name := range same {
		if !slices.Equal(got.values(name), a.sent.values(name)) {
			return strings.ToLower(name) + "-header"
		}
	}
	return ""
}

// belongsTo reports whether m came from the sent message. A server that changes Call-ID still shows it by a Via entry,
// which has the token in its branch.
func (m message) belongsTo(sent message) bool {
	return slices.Equal(m.values("Call-ID"), sent.values("Call-ID")) ||
		slices.ContainsFunc(m.list("Via"), func(entry string) bool { return slices.Contains(sent.list("Via"), entry) })
}

// exchange sends the message under test and a marker, both from the same socket, and returns what arrived at any peer.
// After the grace time a second marker shows that the server has ended its work on the first. Then each peer gets an end
// message from the test and is read up to it. So a message that is in a socket is found, however late the test gets its
// turn on a busy machine. Everything that belongs to neither the message nor the markers is an error, and so is a marker or
// an end message that does not arrive in time. Nothing is sent again.
func (b *bench) exchange(ctx context.Context, from role, token string, probe message) ([]arrival, error) {
	if err := send(b.conns[from], b.server, probe); err != nil {
		return nil, err
	}
	var arrived []arrival
	for i := range 2 {
		marker := token + "-marker-" + strconv.Itoa(i)
		status := newMessage("OPTIONS sip:"+b.ownAddress()+" SIP/2.0", "OPTIONS", marker, []string{b.address(core)}, []header{{"Max-Forwards", "70"}}, "")
		if err := send(b.conns[from], b.server, status); err != nil {
			return nil, err
		}
		found, err := b.await(ctx, core, marker, probe)
		if err != nil {
			return nil, err
		}
		arrived = append(arrived, found...)
		if i == 0 {
			time.Sleep(grace)
		}
	}
	for r, conn := range b.conns {
		end := token + "-end"
		if err := send(conn, portOf(conn), newMessage("SIP/2.0 200 OK", "OPTIONS", end, nil, nil, "")); err != nil {
			return nil, err
		}
		found, err := b.await(ctx, role(r), end, probe)
		if err != nil {
			return nil, err
		}
		arrived = append(arrived, found...)
	}
	return arrived, nil
}

// closingExchange runs after the last case, so that a late message of that case is read too. It judges nothing itself.
func closingExchange(ctx context.Context, b *bench, last string) error {
	if _, err := b.invite(ctx, core, b.uri(other), b.routed(hops70), ""); err != nil {
		return fmt.Errorf("after %s: %w", last, err)
	}
	return nil
}

func send(conn *net.UDPConn, to netip.AddrPort, m message) error {
	if _, err := conn.WriteToUDPAddrPort(m.bytes(), to); err != nil {
		return fmt.Errorf("send to %s: %w", to, err)
	}
	return nil
}

// await reads like readUntil for the wait of the bench, or until ctx ends if that is earlier. If the 200 does not arrive,
// a second look says whether it is late or not there. Both are errors: they say nothing about the server.
func (b *bench) await(ctx context.Context, at role, callID string, probe message) ([]arrival, error) {
	start := time.Now()
	deadline := start.Add(b.wait)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	arrived, err := b.readUntil(deadline, at, callID, probe)
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		return arrived, err
	}
	waited := time.Since(start).Round(time.Millisecond)
	_, lookErr := b.readUntil(time.Now().Add(b.look), at, callID, probe)
	switch {
	case lookErr == nil:
		return nil, fmt.Errorf("%s is late at %s: it was there only after the wait of %s, so nothing is known: %w", callID, at, waited, err)
	case errors.Is(lookErr, os.ErrDeadlineExceeded):
		return nil, fmt.Errorf("%s is not there at %s after a wait of %s plus a look of %s, so nothing is known: %w", callID, at, waited, b.look, err)
	default:
		return nil, fmt.Errorf("look for %s at %s after the wait of %s: %w", callID, at, waited, lookErr)
	}
}

// readUntil reads at a peer up to the 200 with this Call-ID and returns the messages before it. Each must belong to the
// probe. A deadline that has passed is an error, also if the 200 is there.
func (b *bench) readUntil(deadline time.Time, at role, callID string, probe message) ([]arrival, error) {
	if err := b.conns[at].SetReadDeadline(deadline); err != nil {
		return nil, fmt.Errorf("set the read deadline: %w", err)
	}
	var arrived []arrival
	buf := make([]byte, maxPacket)
	for {
		n, _, err := b.conns[at].ReadFromUDPAddrPort(buf)
		if err != nil {
			return nil, fmt.Errorf("read at %s: %w", at, err)
		}
		m, err := parse(buf[:n])
		if err != nil {
			return nil, fmt.Errorf("unreadable message at %s: %w\n%s", at, err, buf[:n])
		}
		switch {
		case m.belongsTo(probe):
			arrived = append(arrived, arrival{at, m, probe})
		case m.values("Call-ID")[0] == callID && m.status() == 200:
			return arrived, nil
		default:
			return nil, fmt.Errorf("message at %s that does not belong to %s:\n%s", at, probe.values("Call-ID")[0], buf[:n])
		}
	}
}

func TestAnAnswerNeedsATagInTo(t *testing.T) {
	request := newMessage("INVITE sip:+15550123@example.com SIP/2.0", "INVITE", "token", []string{"a.example.com"}, nil, "")
	to := request.values("To")[0]
	for _, test := range []struct{ status, to, changed string }{
		{"483 Too Many Hops", to + ";tag=a", ""},
		{"483 Too Many Hops", to + ";tag=a;x=1", ""},
		{"483 Too Many Hops", to, "to-header"},
		{"483 Too Many Hops", to + ";tag=", "to-header"},
		{"483 Too Many Hops", to + ";tag=;x=1", "to-header"},
		{"483 Too Many Hops", "<sip:nobody@example.com>;tag=a", "to-header"},
		{"100 Trying", to, ""},
		{"100 Trying", to + ";tag=a", ""},
		{"100 Trying", to + ";tag=", "to-header"},
	} {
		got := answer(request, test.status).with("To", test.to)
		if changed := (arrival{sender, got, request}).changed(); changed != test.changed {
			t.Errorf("%s with To %s: changed %q, want %q", test.status, test.to, changed, test.changed)
		}
	}
}

func TestExchangeWithoutMarkerIsAnError(t *testing.T) {
	b := newBench(t)
	silent := listenLoopback(t)
	defer func() { _ = silent.Close() }()
	b.server = portOf(silent)
	b.look = grace
	ctx, cancel := context.WithTimeout(t.Context(), grace)
	defer cancel()
	start := time.Now()
	got, err := b.invite(ctx, sender, b.uri(other), nil, "")
	if err == nil || !strings.Contains(err.Error(), "is not there") {
		t.Errorf("a server that says nothing gave %+v, error %v", got, err)
	}
	if took := time.Since(start); took >= b.wait {
		t.Errorf("the exchange took %s, although its context ended after %s", took, grace)
	}
}

// The server answers every later marker, so an exchange that sends a marker again would pass.
func TestExchangeReportsALostMarker(t *testing.T) {
	b := newBench(t)
	startReference(t, b, swallowsMarker)
	b.wait, b.look = grace, grace
	got, err := b.invite(t.Context(), sender, b.uri(other), nil, "")
	if err == nil || !strings.Contains(err.Error(), "is not there") {
		t.Errorf("arrived %+v, error %v", got, err)
	}
}

// With no time to wait, every message is late. The message under test is in the socket before the marker, so the second
// look must read past it.
func TestExchangeReportsALateMarker(t *testing.T) {
	b := newBench(t)
	startReference(t, b, "")
	b.wait, b.look = 0, markerWait
	got, err := b.invite(t.Context(), sender, b.uri(core), nil, "")
	if err == nil || !strings.Contains(err.Error(), "is late") {
		t.Errorf("arrived %+v, error %v", got, err)
	}
}

func TestExchangeRefusesAMessageOfAnotherExchange(t *testing.T) {
	b := newBench(t)
	startReference(t, b, "")
	stale := newMessage("SIP/2.0 200 OK", "INVITE", newToken(), []string{b.address(core)}, nil, "")
	if _, err := b.conns[other].WriteToUDPAddrPort(stale.bytes(), portOf(b.conns[core])); err != nil {
		t.Fatal(err)
	}
	got, err := b.invite(t.Context(), sender, b.uri(other), nil, "")
	if err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Errorf("arrived %+v, error %v", got, err)
	}
}
