// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compat

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// reference is a small stateless proxy that does what the cases ask for, and one thing wrong if it has a fault. It
// follows the message: a request goes to the next Route entry or to the Request-URI, a response or an answer to the
// next Via entry. It looks up no names: a message for a host that is no IP address goes nowhere.
type reference struct {
	conn  *net.UDPConn
	own   string // host:port
	core  string // host:port, only for faults
	fault fault
	// late waits for the answer to the next marker.
	late []outgoing
	// last is what the last request gave, only for repeatsLastRequest.
	last []outgoing
}

type outgoing struct {
	message
	to string // host:port
}

// startReference runs the proxy as the server of the bench until the test ends.
func startReference(t *testing.T, b *bench, f fault) {
	t.Helper()
	conn := listenLoopback(t)
	b.server = portOf(conn)
	s := &reference{conn: conn, own: b.ownAddress(), core: b.address(core), fault: f}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.serve()
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-done
	})
}

// serve ends at the first error. The marker then does not come back, so the test fails.
func (s *reference) serve() {
	buf := make([]byte, maxPacket)
	for {
		n, _, err := s.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		m, err := parse(buf[:n])
		if err != nil {
			return
		}
		for _, out := range s.handle(m) {
			to, err := netip.ParseAddrPort(out.to)
			if err != nil {
				continue
			}
			if _, err := s.conn.WriteToUDPAddrPort(out.bytes(), to); err != nil {
				return
			}
		}
	}
}

func (s *reference) handle(m message) []outgoing {
	var out []outgoing
	switch {
	case m.status() != 0:
		out = s.response(m)
	case m.method() == "OPTIONS" && uriAddress(m.target()) == s.own:
		if s.fault == swallowsMarker {
			s.fault = "" // only the first one
			return nil
		}
		out = append([]outgoing{answer(m, "200 OK")}, s.late...)
		s.late = nil
		return out
	default:
		out = s.request(m)
		if s.fault == repeatsLastRequest {
			s.late, s.last = s.last, out
		}
	}
	if s.fault == sendsTwice {
		out = append(out, out...)
	}
	return out
}

func (s *reference) request(m message) []outgoing {
	// These faults answer like the product.
	wrongAnswer := s.fault == answersWithWrongCSeq || s.fault == answersWithoutToTag
	hops, given := 70, false
	if values := m.values("Max-Forwards"); len(values) > 0 {
		hops, _ = strconv.Atoi(values[0])
		given = true
	}
	if hops == 0 && s.fault != ignoresHopLimit {
		out := answer(m, "483 Too Many Hops")
		if s.fault == answersToCore || wrongAnswer {
			out.to = s.core
		}
		return []outgoing{s.alterAnswer(out)}
	}
	switch {
	case given && hops > 0 && s.fault != keepsMaxForwards:
		m = m.with("Max-Forwards", strconv.Itoa(hops-1))
	case !given && s.fault == addsMaxForwards69:
		m = m.with("Max-Forwards", "69")
	case !given && s.fault != addsNoMaxForwards:
		m = m.with("Max-Forwards", "70")
	}

	routes := m.list("Route")
	if (s.fault == wantsCoreRoute || wrongAnswer) && (len(routes) < 2 || uriAddress(routes[1]) != s.core) {
		out := answer(m, "500 Server Internal Error")
		out.to = s.core
		return []outgoing{s.alterAnswer(out)}
	}
	var own []string
	if len(routes) > 0 && uriAddress(routes[0]) == s.own {
		own, routes = routes[:1], routes[1:]
	}
	target := uriAddress(m.target())
	to := target
	if len(routes) > 0 && s.fault != ignoresRoute {
		to = uriAddress(routes[0])
	}
	if len(routes) > 1 {
		switch s.fault {
		case dropsLastRoute:
			routes = routes[:len(routes)-1]
		case reordersRoutes:
			slices.Reverse(routes[1:])
		}
	}
	switch {
	case s.fault == keepsOwnRoute:
		routes = append(own, routes...)
	case s.fault == rewritesOwnRoute && own != nil:
		routes = append([]string{strings.Replace(own[0], ";lr", ";lr=on", 1)}, routes...)
	case s.fault == dropsAllRoutes:
		routes = nil
	}
	m = m.with("Route", routes...)
	m = m.with("Via", append([]string{"SIP/2.0/UDP " + s.own + ";branch=" + branchOf(m) + "-next"}, m.list("Via")...)...)
	m = s.alter(damageBody(m, s.fault == changesRequestBody, s.fault == dropsRequestBody))

	if s.fault == dropsRequests {
		return nil
	}
	out := []outgoing{{m, to}}
	if s.fault == forks && target != to {
		out = append(out, outgoing{m, target})
	}
	return out
}

func (s *reference) response(m message) []outgoing {
	if s.fault == dropsResponses {
		return nil
	}
	vias := m.list("Via")
	foreign := len(vias) == 0 || !s.isOwnVia(vias[0])
	if foreign && s.fault != forwardsForeignVia && s.fault != forwardsForeignViaLate {
		return nil
	}
	if len(vias) < 2 {
		if s.fault == forwardsSingleVia {
			return []outgoing{{m.with("Via"), s.core}}
		}
		return nil
	}
	out := outgoing{m, viaAddress(vias[1])}
	switch s.fault {
	case keepsOwnVia, respondsToCoreWithOwnVia:
	case dropsAllVias:
		out.message = m.with("Via")
	default:
		out.message = m.with("Via", vias[1:]...)
	}
	if s.fault == respondsToCore || s.fault == respondsToCoreWithOwnVia {
		out.to = s.core
	}
	out.message = s.alter(damageBody(out.message, s.fault == changesResponseBody, s.fault == dropsResponseBody))
	if foreign && s.fault == forwardsForeignViaLate {
		s.late = append(s.late, out)
		return nil
	}
	return []outgoing{out}
}

func (s *reference) isOwnVia(entry string) bool {
	host, port, _ := strings.Cut(viaAddress(entry), ":")
	ownHost, ownPort, _ := strings.Cut(s.own, ":")
	return (host == ownHost || s.fault == comparesOnlyViaPort) && (port == ownPort || s.fault == comparesOnlyViaHost)
}

// alter makes another message out of one that is forwarded.
func (s *reference) alter(m message) message {
	switch {
	case s.fault == forwardsInviteAsBye && m.method() == "INVITE":
		m.start = "BYE sip:nobody@example.com SIP/2.0"
	case s.fault == forwards200As503 && m.status() == 200:
		m.start = "SIP/2.0 503 Service Unavailable"
	case s.fault == changesToTag:
		to, _, _ := strings.Cut(m.values("To")[0], ";tag=")
		m = m.with("To", to+";tag=wrong")
	case s.fault == changesFrom:
		m = m.with("From", "<sip:nobody@example.com>;tag=caller")
	case s.fault == changesCallID:
		m = m.with("Call-ID", "wrong")
	case s.fault == changesCSeq:
		m = m.with("CSeq", "2 "+strings.Fields(m.values("CSeq")[0])[1])
	}
	return m
}

// alterAnswer makes a wrong answer out of an answer.
func (s *reference) alterAnswer(out outgoing) outgoing {
	switch s.fault {
	case answersWithWrongCSeq:
		out.message = out.with("CSeq", "1 BYE")
	case answersWithoutToTag:
		to, _, _ := strings.Cut(out.values("To")[0], ";tag=")
		out.message = out.with("To", to)
	}
	return out
}

// answer makes the server's own answer, for the address in the first Via entry.
func answer(m message, status string) outgoing {
	a := message{start: "SIP/2.0 " + status}
	for _, name := range []string{"Via", "From", "To", "Call-ID", "CSeq"} {
		for _, value := range m.values(name) {
			if name == "To" && !strings.Contains(value, ";tag=") {
				value += ";tag=server"
			}
			a.headers = append(a.headers, header{name, value})
		}
	}
	a.headers = append(a.headers, header{"Content-Length", "0"})
	return outgoing{a, viaAddress(m.list("Via")[0])}
}

// with returns the message with these lines for the header, before all others, and without its old ones.
func (m message) with(name string, values ...string) message {
	var headers []header
	for _, value := range values {
		headers = append(headers, header{name, value})
	}
	for _, h := range m.headers {
		if !h.is(name) {
			headers = append(headers, h)
		}
	}
	m.headers = headers
	return m
}

// damageBody changes the last byte of the body or takes the body away.
func damageBody(m message, change, drop bool) message {
	switch {
	case m.body == "":
	case change:
		m.body = m.body[:len(m.body)-1] + " "
	case drop:
		m.body = ""
		m = m.with("Content-Length", "0")
	}
	return m
}

// viaAddress returns host:port of a Via entry.
func viaAddress(entry string) string {
	_, address, _ := strings.Cut(entry, " ")
	address, _, _ = strings.Cut(address, ";")
	return address
}

func branchOf(m message) string {
	_, branch, _ := strings.Cut(m.list("Via")[0], ";branch=")
	return branch
}

// uriAddress returns host:port of a SIP URI, with or without angle brackets. The host is the one in maddr if there is
// one.
func uriAddress(uri string) string {
	address, params, _ := strings.Cut(strings.TrimPrefix(strings.Trim(uri, "<>"), "sip:"), ";")
	if _, rest, user := strings.Cut(address, "@"); user {
		address = rest
	}
	for param := range strings.SplitSeq(params, ";") {
		if host, found := strings.CutPrefix(param, "maddr="); found {
			_, port, _ := strings.Cut(address, ":")
			address = host + ":" + port
		}
	}
	return address
}
