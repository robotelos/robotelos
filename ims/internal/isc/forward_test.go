// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

// Only four things change: our Via entry is added, our Route entry is gone, Max-Forwards is one lower, and spaces
// around a header value are normalized. Every other byte stays, also in headers sipgo would write differently.
func TestARequestKeepsEveryOtherByte(t *testing.T) {
	out, to, event := handle(t, newServer(testConfig()), invite(), firstIP)
	branch := ownBranch(t, out)
	want := invite()
	for _, change := range [][2]string{
		{" SIP/2.0\r\n", " SIP/2.0\r\nVia: SIP/2.0/UDP as.ims.example:5090;branch=" + branch + "\r\n"},
		{ownRoute, ""},
		{"Max-Forwards: 67", "Max-Forwards: 66"},
		{"X-Unknown-Vendor:   keep", "X-Unknown-Vendor: keep"},
		{"x-empty:\r\n", "x-empty: \r\n"},
	} {
		if !strings.Contains(want, change[0]) {
			t.Fatalf("the fixture lacks %q", change[0])
		}
		want = strings.Replace(want, change[0], change[1], 1)
	}
	if out != want {
		t.Errorf("forwarded message differs\n got: %q\nwant: %q", out, want)
	}
	if to != firstCore.Addr {
		t.Errorf("sent to %v, want the configured address %v", to, firstCore.Addr)
	}
	if want := (Event{ForwardedRequest, Originating, "INVITE"}); event != want {
		t.Errorf("event %+v, want %+v", event, want)
	}
}

func TestAResponseKeepsEveryOtherByte(t *testing.T) {
	const ours = "SIP/2.0/UDP as.ims.example:5090;branch=z9hG4bK00112233445566778899aabbccddeeff"
	rest := "Via: SIP/2.0/UDP pcscf.ims.example:5060;received=192.0.2.9;branch=z9hG4bKpc1;x=\"a,b;c\"\r\n" +
		"Record-Route: <sip:mt@scscf.ims.example:6060;lr=on>,<sip:mo@pcscf.ims.example;lr=on>\r\n" +
		"f: Alice Example <sip:+4930999@ims.example>;tag=a1\r\n" +
		"To: <tel:+4930123456>;tag=b2\r\nCall-ID: 5f2b-call@2001:db8::1\r\nCSeq: 1 INVITE\r\n" +
		"Contact: sip:bob@192.0.2.2;+g.3gpp.smsip\r\nP-Charging-Vector: icid-value=\"a-b-c\";orig-ioi=home.example;term-ioi=other.example\r\n" +
		"X-Unknown-Vendor: keep  THIS\r\nContent-Type: application/sdp\r\nContent-Length: " + strconv.Itoa(len(sdpBody)) + "\r\n\r\n" + sdpBody
	const next = "SIP/2.0/UDP 192.0.2.10:6060;branch=" + inBranch
	for _, status := range []string{"100 Trying", "183 Session Progress", "200 OK", "487 Request Terminated", "503 Service Unavailable"} {
		for name, vias := range map[string]string{
			"own header":  "Via: " + ours + "\r\nVia: " + next + "\r\n",
			"shared list": "v: " + ours + " , " + next + "\r\n",
		} {
			in := "SIP/2.0 " + status + "\r\n" + vias + rest
			wantVia := "Via: " + next + "\r\n"
			if name == "shared list" {
				wantVia = "v: " + next + "\r\n"
			}
			want := "SIP/2.0 " + status + "\r\n" + wantVia + rest
			out, to, event := handle(t, newServer(testConfig()), in, firstIP)
			if out != want {
				t.Errorf("%s, %s: forwarded response differs\n got: %q\nwant: %q", status, name, out, want)
			}
			if to != firstCore.Addr || event != (Event{ForwardedResponse, DirectionUnknown, "INVITE"}) {
				t.Errorf("%s, %s: sent to %v, event %+v", status, name, to, event)
			}
		}
	}
}

// The branch comes from the incoming branch only, so a second server, or the same one after a restart, gives a
// repeated message, the CANCEL and the ACK the same branch as the call setup.
func TestTwoInstancesForwardTheSame(t *testing.T) {
	first, second := newServer(testConfig()), newServer(testConfig())
	setup, _, _ := handle(t, first, invite(), firstIP)
	branch := ownBranch(t, setup)
	for name, packet := range map[string]string{"INVITE": invite(), "CANCEL": routed("CANCEL"), "ACK": routed("ACK")} {
		a, _, event := handle(t, first, packet, firstIP)
		b, _, _ := handle(t, second, packet, firstIP)
		if a != b {
			t.Errorf("%s: two instances differ\n%q\n%q", name, a, b)
		}
		if got := ownBranch(t, a); got != branch {
			t.Errorf("%s: branch %s, want that of the call setup %s", name, got, branch)
		}
		if event.Result != ForwardedRequest || event.Method != name {
			t.Errorf("%s: event %+v", name, event)
		}
	}
	other, _, _ := handle(t, first, strings.Replace(invite(), inBranch, inBranch+"x", 1), firstIP)
	if ownBranch(t, other) == branch {
		t.Error("another incoming branch got the same branch")
	}
}

func TestMaxForwardsIsAddedWhenMissing(t *testing.T) {
	out, _, event := handle(t, newServer(testConfig()), strings.Replace(invite(), "Max-Forwards: 67\r\n", "", 1), firstIP)
	if got := headerLines(out, "Max-Forwards"); len(got) != 1 || got[0] != "70" {
		t.Errorf("Max-Forwards %q, want 70", got)
	}
	if event.Result != ForwardedRequest {
		t.Errorf("event %+v", event)
	}
}

func TestRoutesThatAreAccepted(t *testing.T) {
	const core = "<sip:mark@scscf.ims.example:6060;lr>"
	for name, tc := range map[string]struct {
		listen, host, routes, left string
	}{
		"one list":             {"", "", "Route: <sip:as.ims.example:5090;lr> , " + core + ",<sip:next.example;lr>\r\n", core + ",<sip:next.example;lr>"},
		"name in another case": {"", "", "route: <sip:AS.IMS.Example:5090;LR;Transport=UDP>\r\nRoute: " + core + "\r\n", core},
		"core by address":      {"", "", "Route: <sip:as.ims.example:5090;lr>\r\nRoute: <sip:192.0.2.10:6060;lr>\r\n", "<sip:192.0.2.10:6060;lr>"},
		"core without a port":  {"", "", "Route: <sip:as.ims.example:5090;lr>\r\nRoute: <sip:scscf.ims.example;lr>\r\n", "<sip:scscf.ims.example;lr>"},
		"AS without a port":    {"192.0.2.50:5060", "", "Route: <sip:as.ims.example;lr>\r\nRoute: " + core + "\r\n", core},
		"AS by IPv6 address":   {"", "2001:db8::50", "Route: <sip:[2001:DB8:0::50]:5090;lr>\r\nRoute: " + core + "\r\n", core},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig()
			if tc.listen != "" {
				cfg.Listen = netip.MustParseAddrPort(tc.listen)
			}
			if tc.host != "" {
				cfg.Host = tc.host
			}
			out, _, event := handle(t, newServer(cfg), request("INVITE", "sip:b@ims.example", tc.routes+"Max-Forwards: 9\r\n"), firstIP)
			if event.Result != ForwardedRequest {
				t.Fatalf("event %+v, want it forwarded", event)
			}
			if got := headerLines(out, "Route"); len(got) != 1 || got[0] != tc.left {
				t.Errorf("Route left %q, want %q", got, tc.left)
			}
		})
	}
}

// An IPv6 host stands in brackets in the Via entry, and the answer to it is recognized.
func TestAnIPv6HostWorksInBothWays(t *testing.T) {
	cfg := testConfig()
	cfg.Host = "2001:db8::50"
	s := newServer(cfg)
	out, _, _ := handle(t, s, request("INVITE", "sip:b@ims.example", "Route: <sip:[2001:db8::50]:5090;lr>\r\n"+coreRoute), firstIP)
	vias := headerLines(out, "Via")
	if len(vias) != 2 || !strings.HasPrefix(vias[0], "SIP/2.0/UDP [2001:db8::50]:5090;branch=z9hG4bK") {
		t.Fatalf("Via %q", vias)
	}
	response := "SIP/2.0 180 Ringing\r\nVia: " + vias[0] + "\r\nVia: " + vias[1] + "\r\nCSeq: 7 INVITE\r\nContent-Length: 0\r\n\r\n"
	if _, _, event := handle(t, s, response, firstIP); event.Result != ForwardedResponse {
		t.Errorf("event %+v, want the response forwarded", event)
	}
}

func TestTwoCoreServersDoNotMix(t *testing.T) {
	s := newServer(testConfig())
	// The second core server may not use the route of the first.
	out, to, event := handle(t, s, routed("INVITE"), secondIP)
	if event.Result != Answered500 || to != secondCore.Addr || !strings.HasPrefix(out, "SIP/2.0 500 ") {
		t.Errorf("route of the other core server: %+v to %v", event, to)
	}
	own := strings.Replace(routed("INVITE"), "scscf.ims.example:6060", "scscf2.ims.example:6061", 1)
	if _, to, event = handle(t, s, own, secondIP); event.Result != ForwardedRequest || to != secondCore.Addr {
		t.Errorf("own route: %+v to %v, want it back at %v", event, to, secondCore.Addr)
	}
	response := "SIP/2.0 200 OK\r\nVia: SIP/2.0/UDP as.ims.example:5090;branch=z9hG4bKa\r\n" + topVia + "CSeq: 1 INVITE\r\nContent-Length: 0\r\n\r\n"
	if _, to, event = handle(t, s, response, secondIP); event.Result != ForwardedResponse || to != secondCore.Addr {
		t.Errorf("response: %+v to %v, want it back at %v", event, to, secondCore.Addr)
	}
}

func TestDirectionAndMethod(t *testing.T) {
	for name, tc := range map[string]struct {
		method, served string
		want           Event
	}{
		"originating":     {"INVITE", "P-Served-User: <sip:a@ims.example>;sescase=orig;regstate=reg\r\n", Event{ForwardedRequest, Originating, "INVITE"}},
		"terminating":     {"INVITE", "p-served-user: <sip:a@ims.example> ; SesCase = term\r\n", Event{ForwardedRequest, Terminating, "INVITE"}},
		"no sescase":      {"MESSAGE", "P-Served-User: <sip:a@ims.example>\r\n", Event{ForwardedRequest, DirectionUnknown, "MESSAGE"}},
		"unknown sescase": {"MESSAGE", "P-Served-User: <sip:a@ims.example>;sescase=x\r\n", Event{ForwardedRequest, DirectionUnknown, "MESSAGE"}},
		"broken header":   {"INVITE", "P-Served-User: <sip:a\r\n", Event{ForwardedRequest, DirectionUnknown, "INVITE"}},
		"no header":       {"INVITE", "", Event{ForwardedRequest, DirectionUnknown, "INVITE"}},
		"invented method": {"EVIL4711", "", Event{ForwardedRequest, DirectionUnknown, "other"}},
	} {
		_, _, event := handle(t, newServer(testConfig()), request(tc.method, "sip:b@ims.example", ownRoute+coreRoute+tc.served), firstIP)
		if event != tc.want {
			t.Errorf("%s: event %+v, want %+v", name, event, tc.want)
		}
	}
}

// What a message loses on its way is limited to what SIP allows: line folding becomes one space, bytes after the
// announced body are cut, and a missing Content-Length is added.
func TestWhatTheMessageLibraryStillChanges(t *testing.T) {
	s := newServer(testConfig())
	base := routed("INVITE")
	out, _, _ := handle(t, s, strings.Replace(base, "Max-Forwards", "X-Folded: one\r\n \t two\r\nMax-Forwards", 1), firstIP)
	if got := headerLines(out, "X-Folded"); len(got) != 1 || got[0] != "one two" {
		t.Errorf("folded header %q, want one line", got)
	}
	out, _, _ = handle(t, s, base+"trailing", firstIP)
	if !strings.HasSuffix(out, "Content-Length: 0\r\n\r\n") {
		t.Errorf("bytes after the body were kept: %q", out)
	}
	out, _, _ = handle(t, s, strings.Replace(base, "Content-Length: 0\r\n", "", 1)+"body", firstIP)
	if !strings.HasSuffix(out, "Content-Length: 4\r\n\r\nbody") {
		t.Errorf("missing Content-Length: %q", out)
	}
	out, _, _ = handle(t, s, strings.Replace(base, "Content-Length: 0", "l: 0", 1), firstIP)
	if got := headerLines(out, "Content-Length"); len(got) != 1 || got[0] != "0" {
		t.Errorf("compact Content-Length %q, want the long name", got)
	}
}

// The method of a response comes from CSeq. A response without a usable one is still forwarded.
func TestTheMethodOfAResponse(t *testing.T) {
	for cseq, want := range map[string]string{
		"CSeq: 1 BYE\r\n": "BYE", "cseq: 1 EVIL4711\r\n": "other", "CSeq: 1\r\n": "unknown", "": "unknown",
	} {
		in := "SIP/2.0 200 OK\r\nVia: SIP/2.0/UDP as.ims.example:5090;branch=z9hG4bKa\r\n" + topVia + cseq + "Content-Length: 0\r\n\r\n"
		if _, _, event := handle(t, newServer(testConfig()), in, firstIP); event != (Event{ForwardedResponse, DirectionUnknown, want}) {
			t.Errorf("%q: event %+v, want method %s", cseq, event, want)
		}
	}
}
