// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/emiago/sipgo/sip"
)

const (
	// branchPrefix marks a branch made by the rules of RFC 3261. Only such a branch is unique to its message.
	branchPrefix = "z9hG4bK"
	standardPort = 5060
	// defaultMaxForwards is what RFC 3261 section 16.6 asks for when the header is missing.
	defaultMaxForwards = 70
)

// methods is the closed set of method labels (Event.Method).
var methods = map[string]bool{
	"INVITE": true, "ACK": true, "CANCEL": true, "BYE": true, "REGISTER": true, "OPTIONS": true, "SUBSCRIBE": true,
	"NOTIFY": true, "REFER": true, "INFO": true, "MESSAGE": true, "PRACK": true, "UPDATE": true, "PUBLISH": true,
}

func methodLabel(method string) string {
	if methods[method] {
		return method
	}
	return methodOther
}

// handle decides about one packet: what to send, where to, and what to count. An empty out means that nothing is sent.
func (s *Server) handle(packet []byte, source netip.Addr) (out []byte, to netip.AddrPort, event Event) {
	event = Event{Direction: DirectionUnknown, Method: methodUnknown}
	peer, trusted := s.peers[source.Unmap()]
	if !trusted {
		event.Result = DroppedUntrusted
		return nil, netip.AddrPort{}, event
	}
	m, err := parseMessage(packet)
	if err != nil {
		event.Result = DroppedMalformed
		return nil, peer.Addr, event
	}
	if m.method == "" {
		event.Method = responseMethod(m)
		event.Result = s.forwardResponse(m)
	} else {
		event.Method = methodLabel(m.method)
		event.Direction = direction(m)
		event.Result = s.handleRequest(m, peer)
	}
	switch event.Result {
	case ForwardedRequest, ForwardedResponse, Answered200, Answered483, Answered500, Answered503:
		return m.bytes(), peer.Addr, event
	default:
		return nil, peer.Addr, event
	}
}

// forwardResponse takes our Via entry off a response.
func (s *Server) forwardResponse(m *message) Result {
	vias, count, ok := m.firstTwo("Via", "v")
	if !ok {
		return DroppedMalformed
	}
	if count < 2 {
		return DroppedVia
	}
	via := parseVia(vias[0])
	if via == nil || !sameHost(via.Host, s.cfg.Host) || portOr(via.Port, standardPort) != int(s.cfg.Listen.Port()) {
		return DroppedVia
	}
	m.removeFirst("Via", "v")
	return ForwardedResponse
}

// handleRequest changes m into what is sent: the request to forward, or our answer.
func (s *Server) handleRequest(m *message, peer Peer) Result {
	vias, _, viasOK := m.firstTwo("Via", "v")
	routes, routeCount, routesOK := m.firstTwo("Route", "")
	if !viasOK || !routesOK {
		return DroppedMalformed
	}
	via := parseVia(vias[0])
	if via == nil {
		return DroppedVia
	}
	branch := param(via.Params, "branch")
	if !strings.HasPrefix(branch, branchPrefix) {
		return DroppedVia
	}
	isACK := m.method == "ACK"
	if isACK && m.confirmsOwnAnswer(branch) {
		return DroppedOwnACK
	}
	ownRoute := routeCount > 0 && s.isOwnRoute(routes[0])
	if m.method == "OPTIONS" && (routeCount == 0 || routeCount == 1 && ownRoute) && s.isOwnAddress(&m.target) {
		if s.stopping.Load() {
			return answer(m, branch, sip.StatusServiceUnavailable, "Service Unavailable", Answered503)
		}
		return answer(m, branch, sip.StatusOK, "OK", Answered200)
	}
	hopsAt := m.index("Max-Forwards", "")
	hops := uint64(defaultMaxForwards + 1)
	if hopsAt >= 0 {
		var err error
		if hops, err = strconv.ParseUint(m.fields[hopsAt].value, 10, 32); err != nil {
			return DroppedMalformed
		}
	}
	if hops == 0 {
		if isACK {
			return DroppedLoop
		}
		return answer(m, branch, sip.StatusTooManyHops, "Too Many Hops", Answered483)
	}
	if !ownRoute || routeCount < 2 || !isPeerRoute(routes[1], peer) {
		if isACK {
			return DroppedRoute
		}
		return answer(m, branch, sip.StatusInternalServerError, "Server Internal Error", Answered500)
	}
	added := []field{{"Via", s.ownVia(branch)}}
	if left := strconv.FormatUint(hops-1, 10); hopsAt >= 0 {
		m.fields[hopsAt].value = left
	} else {
		added = append(added, field{"Max-Forwards", left})
	}
	m.removeFirst("Route", "")
	m.fields = append(added, m.fields...)
	return ForwardedRequest
}

// ownVia is our Via entry. Its branch depends only on the incoming branch (RFC 3261 section 16.11), so a repeated
// message, the CANCEL and the ACK of a failed call get the same one, also from another instance.
func (s *Server) ownVia(branch string) string {
	return "SIP/2.0/UDP " + net.JoinHostPort(s.cfg.Host, strconv.Itoa(int(s.cfg.Listen.Port()))) + ";branch=" + branchPrefix + digest("branch", branch)
}

func digest(use, branch string) string {
	sum := sha256.Sum256([]byte(use + "|" + branch))
	return hex.EncodeToString(sum[:16])
}

// ownTag is the tag we put in the To header of our answer to the request with this branch.
func ownTag(branch string) string { return digest("tag", branch) }

// confirmsOwnAnswer reports whether an ACK is for an answer of our own: it has the branch of that request and the tag we
// made for it. An answer to a request that already had a tag has none of ours, so its ACK is not recognized.
func (m *message) confirmsOwnAnswer(branch string) bool {
	i := m.index("To", "t")
	if i < 0 {
		return false
	}
	tag, _, _ := toTag(m.fields[i].value)
	return tag == ownTag(branch)
}

// answer turns a request into our answer to it (RFC 3261 section 8.2.6). The tag in To depends only on the incoming
// branch, so a repeated request gets the same answer.
func answer(m *message, branch string, status int, reason string, result Result) Result {
	var kept []field
	var from, to, callID, cseq bool
	for _, f := range m.fields {
		switch {
		case f.is("Via", "v"):
		case f.is("From", "f"):
			from = true
		case f.is("Call-ID", "i"):
			callID = true
		case f.is("CSeq", ""):
			cseq = true
		case f.is("To", "t"):
			to = true
			_, tagged, ok := toTag(f.value)
			if !ok {
				return DroppedMalformed
			}
			if !tagged {
				f.value += ";tag=" + ownTag(branch)
			}
		default:
			continue
		}
		kept = append(kept, f)
	}
	if !from || !to || !callID || !cseq {
		return DroppedMalformed
	}
	m.startLine = "SIP/2.0 " + strconv.Itoa(status) + " " + reason
	m.fields = append(kept, field{"Content-Length", "0"})
	m.body = nil
	return result
}

// isOwnAddress reports whether a request URI means the Application Server itself.
func (s *Server) isOwnAddress(uri *sip.Uri) bool {
	if uri.Scheme != "sip" || portOr(uri.Port, standardPort) != int(s.cfg.Listen.Port()) {
		return false
	}
	if sameHost(uri.Host, s.cfg.Host) {
		return true
	}
	ip, ok := parseIP(uri.Host)
	return ok && (s.cfg.Listen.Addr().IsUnspecified() || ip == s.cfg.Listen.Addr().Unmap())
}

func (s *Server) isOwnRoute(entry string) bool {
	uri, ok := readRoute(entry)
	return ok && isPlain(entry) && sameHost(uri.host, s.cfg.Host) && portOr(uri.port, standardPort) == int(s.cfg.Listen.Port())
}

func isPeerRoute(entry string, peer Peer) bool {
	uri, ok := readRoute(entry)
	return ok && (sameHost(uri.host, peer.Name) || sameHost(uri.host, peer.Addr.Addr().String())) &&
		portOr(uri.port, int(peer.Addr.Port())) == int(peer.Addr.Port())
}

func portOr(port, missing int) int {
	if port == 0 {
		return missing
	}
	return port
}

func parseIP(host string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
	return ip.Unmap(), err == nil
}

// sameHost compares two hosts: IP addresses by value, names without regard to the case of ASCII letters.
func sameHost(a, b string) bool {
	ipA, isA := parseIP(a)
	ipB, isB := parseIP(b)
	if isA && isB {
		return ipA == ipB
	}
	return !isA && !isB && foldASCII(a, b)
}

// direction reads sescase from P-Served-User.
func direction(m *message) Direction {
	i := m.index("P-Served-User", "")
	if i < 0 {
		return DirectionUnknown
	}
	var user sip.Uri
	var params sip.HeaderParams
	if _, err := sip.ParseAddressValue(m.fields[i].value, &user, &params); err != nil {
		return DirectionUnknown
	}
	switch strings.ToLower(param(params, "sescase")) {
	case "orig":
		return Originating
	case "term":
		return Terminating
	default:
		return DirectionUnknown
	}
}

// responseMethod reads the method a response belongs to from CSeq.
func responseMethod(m *message) string {
	i := m.index("CSeq", "")
	if i < 0 {
		return methodUnknown
	}
	parts := strings.Fields(m.fields[i].value)
	if len(parts) != 2 {
		return methodUnknown
	}
	return methodLabel(parts[1])
}
