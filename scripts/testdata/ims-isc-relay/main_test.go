// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/emiago/sipgo/sip"
)

const returnRoute = "<sip:opaque-token@scscf.test:6060;lr;sescase=opaque>"

func parse(t *testing.T, lines ...string) sip.Message {
	t.Helper()
	msg, err := sip.ParseMessage([]byte(strings.Join(lines, "\r\n") + "\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

func invite(t *testing.T, route string) sip.Message {
	t.Helper()
	return parse(t,
		"INVITE sip:callee@test SIP/2.0",
		"Via: SIP/2.0/UDP scscf.test:6060;branch=z9hG4bK-original",
		"Route: "+route,
		"Max-Forwards: 11",
		"P-Served-User: <sip:caller@test>;sescase=orig;regstate=reg",
		"Content-Length: 0",
	)
}

func TestReturnsInitialRequestWithoutChangingTheContinuationRoute(t *testing.T) {
	r := relay{localHost: "as.test", localPort: 5090, peer: netip.MustParseAddrPort("192.0.2.1:6060"), peerHost: "scscf.test"}
	firstRoute := "<sip:as.test:5090;lr>, " + returnRoute
	var previousBranch string
	for range 2 {
		req := invite(t, firstRoute).(*sip.Request)
		if err := r.forward(req); err != nil {
			t.Fatal(err)
		}
		routes := req.GetHeaders("Route")
		if len(routes) != 1 || routes[0].Value() != returnRoute {
			t.Fatalf("unexpected continuation route: %v", routes)
		}
		if req.Recipient.String() != "sip:callee@test" || *req.MaxForwards() != 10 ||
			req.GetHeader("P-Served-User").Value() != "<sip:caller@test>;sescase=orig;regstate=reg" {
			t.Fatal("proxy changed the request URI, hop count, or served user incorrectly")
		}
		branch, _ := req.Via().Params.Get("branch")
		if branch == "z9hG4bK-original" || (previousBranch != "" && branch != previousBranch) {
			t.Fatal("invalid outgoing branch for a retransmission")
		}
		previousBranch = branch
	}
}

func TestRejectsUnboundContinuationRoutes(t *testing.T) {
	r := relay{localHost: "as.test", localPort: 5090, peer: netip.MustParseAddrPort("192.0.2.1:6060"), peerHost: "scscf.test"}
	for _, route := range []string{
		"<sip:as.test:5090;lr>",
		"<sip:elsewhere.test:5090;lr>, " + returnRoute,
		"<sip:as.test:5090;lr>, <sip:token@elsewhere.test:6060;lr>",
		"<sip:as.test:5090;lr>, <sip:token@scscf.test:6060;lr;maddr=elsewhere.test>",
	} {
		if err := r.forward(invite(t, route)); err == nil {
			t.Fatalf("accepted invalid ISC routes: %s", route)
		}
	}
}

func TestPopsOnlyTheRelaysViaOnResponse(t *testing.T) {
	r := relay{localHost: "as.test", localPort: 5090}
	res := parse(t,
		"SIP/2.0 486 Busy Here",
		"Via: SIP/2.0/UDP as.test:5090;branch=z9hG4bK-outgoing",
		"Via: SIP/2.0/UDP scscf.test:6060;branch=z9hG4bK-original",
		"Content-Length: 0",
	).(*sip.Response)
	if err := r.forward(res); err != nil {
		t.Fatal(err)
	}
	branch, _ := res.Via().Params.Get("branch")
	if branch != "z9hG4bK-original" {
		t.Fatalf("remaining Via has branch %q", branch)
	}
}
