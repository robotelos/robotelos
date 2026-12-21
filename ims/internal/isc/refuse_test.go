// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"net/netip"
	"strings"
	"testing"
)

func TestAnUntrustedSenderIsDroppedBeforeParsing(t *testing.T) {
	for _, packet := range []string{routed("INVITE"), request("OPTIONS", "sip:as.ims.example:5090", ""), "not SIP"} {
		out, _, event := handle(t, newServer(testConfig()), packet, "192.0.2.99")
		// The method stays unknown, also for a valid message: it was not read.
		wantDropped(t, out, event, Event{DroppedUntrusted, DirectionUnknown, "unknown"})
	}
}

func TestAMappedAddressIsTheSameAddress(t *testing.T) {
	_, to, event := handle(t, newServer(testConfig()), routed("INVITE"), "::ffff:"+firstIP)
	if event.Result != ForwardedRequest || to != firstCore.Addr {
		t.Errorf("mapped sender: %+v to %v", event, to)
	}
	cfg := testConfig()
	cfg.Peers[0].Addr = netip.MustParseAddrPort("[::ffff:" + firstIP + "]:6060")
	if _, to, event = handle(t, newServer(cfg), routed("INVITE"), firstIP); event.Result != ForwardedRequest || to != firstCore.Addr {
		t.Errorf("mapped peer: %+v to %v", event, to)
	}
}

// wrongRoutes are the Route headers a request may not have.
var wrongRoutes = map[string]string{
	"none":                      "",
	"only the AS":               ownRoute,
	"wrong order":               coreRoute + ownRoute,
	"other AS name":             "Route: <sip:other.ims.example:5090;lr>\r\n" + coreRoute,
	"AS by its address":         "Route: <sip:192.0.2.50:5090;lr>\r\n" + coreRoute,
	"other AS port":             "Route: <sip:as.ims.example:5091;lr>\r\n" + coreRoute,
	"AS without its port":       "Route: <sip:as.ims.example;lr>\r\n" + coreRoute,
	"AS without lr":             "Route: <sip:as.ims.example:5090>\r\n" + coreRoute,
	"AS with lr outside":        "Route: <sip:as.ims.example:5090>;lr\r\n" + coreRoute,
	"AS over TCP":               "Route: <sip:as.ims.example:5090;lr;transport=tcp>\r\n" + coreRoute,
	"AS with sips":              "Route: <sips:as.ims.example:5090;lr>\r\n" + coreRoute,
	"AS with maddr":             "Route: <sip:as.ims.example:5090;lr;maddr=192.0.2.66>\r\n" + coreRoute,
	"other core name":           ownRoute + "Route: <sip:evil.example:6060;lr>\r\n",
	"other core address":        ownRoute + "Route: <sip:192.0.2.66:6060;lr>\r\n",
	"other core port":           ownRoute + "Route: <sip:scscf.ims.example:5060;lr>\r\n",
	"core without lr":           ownRoute + "Route: <sip:scscf.ims.example:6060>\r\n",
	"core over TCP":             ownRoute + "Route: <sip:scscf.ims.example:6060;lr;transport=tcp>\r\n",
	"core with sips":            ownRoute + "Route: <sips:scscf.ims.example:6060;lr>\r\n",
	"core with maddr":           ownRoute + "Route: <sip:scscf.ims.example:6060;lr;MAddr=192.0.2.66>\r\n",
	"entry that is no address":  ownRoute + "Route: <sip:scscf\r\n",
	"entry of an unknown kind":  "Route: <tel:+4930>\r\n" + coreRoute,
	"entry with a broken port":  "Route: <sip:as.ims.example:x;lr>\r\n" + coreRoute,
	"core hidden in a name":     ownRoute + "Route: \"<sip:scscf.ims.example:6060;lr>\" <sip:evil.example;lr>\r\n",
	"entries without a bracket": "Route: sip:as.ims.example:5090;lr\r\n" + coreRoute,
}

func TestWrongRoutesGet500AndAnACKGetsNothing(t *testing.T) {
	for name, routes := range wrongRoutes {
		t.Run(name, func(t *testing.T) {
			s := newServer(testConfig())
			out, to, event := handle(t, s, request("INVITE", "sip:b@ims.example", routes), firstIP)
			if want := (Event{Answered500, DirectionUnknown, "INVITE"}); event != want || to != firstCore.Addr || !strings.HasPrefix(out, "SIP/2.0 500 Server Internal Error\r\n") {
				t.Errorf("INVITE: %+v to %v: %q", event, to, out)
			}
			out, _, event = handle(t, s, request("ACK", "sip:b@ims.example", routes), firstIP)
			wantDropped(t, out, event, Event{DroppedRoute, DirectionUnknown, "ACK"})
		})
	}
}

func TestALoopGets483AndAnACKGetsNothing(t *testing.T) {
	s := newServer(testConfig())
	// The count is checked before the routes.
	for name, routes := range map[string]string{"right routes": ownRoute + coreRoute, "wrong routes": ""} {
		out, to, event := handle(t, s, request("INVITE", "sip:b@ims.example", routes+"Max-Forwards: 0\r\n"), firstIP)
		if event.Result != Answered483 || to != firstCore.Addr || !strings.HasPrefix(out, "SIP/2.0 483 Too Many Hops\r\n") {
			t.Errorf("%s: %+v to %v: %q", name, event, to, out)
		}
	}
	out, _, event := handle(t, s, request("ACK", "sip:b@ims.example", ownRoute+coreRoute+"Max-Forwards: 0\r\n"), firstIP)
	wantDropped(t, out, event, Event{DroppedLoop, DirectionUnknown, "ACK"})
	out, _, event = handle(t, s, request("INVITE", "sip:b@ims.example", ownRoute+coreRoute+"Max-Forwards: 1\r\n"), firstIP)
	if got := headerLines(out, "Max-Forwards"); event.Result != ForwardedRequest || len(got) != 1 || got[0] != "0" {
		t.Errorf("last hop: %+v, Max-Forwards %q", event, got)
	}
}

func TestARequestWithoutAUsableViaIsDropped(t *testing.T) {
	for name, via := range map[string]string{
		"no Via":             "",
		"no branch":          "Via: SIP/2.0/UDP 192.0.2.10:6060;rport\r\n",
		"old branch":         "Via: SIP/2.0/UDP 192.0.2.10:6060;branch=1234\r\n",
		"not a Via":          "Via: nonsense\r\n",
		"only second usable": "Via: SIP/2.0/UDP 192.0.2.10:6060\r\n" + topVia,
	} {
		for _, method := range []string{"INVITE", "ACK", "OPTIONS"} {
			out, _, event := handle(t, newServer(testConfig()), strings.Replace(routed(method), topVia, via, 1), firstIP)
			if want := (Event{DroppedVia, DirectionUnknown, method}); event != want || out != "" {
				t.Errorf("%s %s: event %+v, sent %q", method, name, event, out)
			}
		}
	}
}

func TestABranchAfterUnusualParametersIsFound(t *testing.T) {
	via := "Via: SIP/2.0/UDP 192.0.2.10:6060;x=\"a;b\"; Branch = " + inBranch + "\r\n"
	out, _, event := handle(t, newServer(testConfig()), strings.Replace(routed("INVITE"), topVia, via, 1), firstIP)
	if event.Result != ForwardedRequest {
		t.Fatalf("event %+v", event)
	}
	plain, _, _ := handle(t, newServer(testConfig()), routed("INVITE"), firstIP)
	if ownBranch(t, out) != ownBranch(t, plain) {
		t.Error("the same branch written differently gave another branch")
	}
}

func TestAResponseThatIsNotForUsIsDropped(t *testing.T) {
	const ours = "Via: SIP/2.0/UDP as.ims.example:5090;branch=z9hG4bKa\r\n"
	for name, vias := range map[string]string{
		"no Via":           "",
		"only ours":        ours,
		"other name first": topVia + ours,
		"other port":       "Via: SIP/2.0/UDP as.ims.example:5091;branch=z9hG4bKa\r\n" + topVia,
		"no port":          "Via: SIP/2.0/UDP as.ims.example;branch=z9hG4bKa\r\n" + topVia,
		"broken first":     "Via: nonsense\r\n" + ours + topVia,
	} {
		out, _, event := handle(t, newServer(testConfig()), "SIP/2.0 200 OK\r\n"+vias+"CSeq: 1 INVITE\r\nContent-Length: 0\r\n\r\n", firstIP)
		if want := (Event{DroppedVia, DirectionUnknown, "INVITE"}); event != want || out != "" {
			t.Errorf("%s: event %+v, sent %q", name, event, out)
		}
	}
}

func TestAMessageThatCannotBeParsedIsDropped(t *testing.T) {
	for name, packet := range map[string]string{
		"empty":                "",
		"keep-alive":           "\r\n\r\n",
		"text":                 "hello",
		"no end of headers":    "INVITE sip:b@ims.example SIP/2.0\r\n" + topVia,
		"header without colon": strings.Replace(routed("INVITE"), "Call-ID: call-1", "Call-ID", 1),
		"body is too short":    strings.Replace(routed("INVITE"), "Content-Length: 0", "Content-Length: 9", 1),
		"length is no number":  strings.Replace(routed("INVITE"), "Content-Length: 0", "Content-Length: x", 1),
		"status is no number":  "SIP/2.0 abc OK\r\n\r\n",
	} {
		out, _, event := handle(t, newServer(testConfig()), packet, firstIP)
		if want := (Event{DroppedMalformed, DirectionUnknown, "unknown"}); event != want || out != "" {
			t.Errorf("%s: event %+v, sent %q", name, event, out)
		}
	}
	out, _, event := handle(t, newServer(testConfig()), strings.Replace(routed("INVITE"), "Max-Forwards: 10", "Max-Forwards: ten", 1), firstIP)
	wantDropped(t, out, event, Event{DroppedMalformed, DirectionUnknown, "INVITE"})
}

// Our own answer carries what RFC 3261 section 8.2.6 asks for, and a repeated request gets the same bytes.
func TestAnAnswerOfOurOwn(t *testing.T) {
	in := strings.NewReplacer(ownRoute, "", coreRoute, "").Replace(invite())
	out, to, event := handle(t, newServer(testConfig()), in, firstIP)
	again, _, _ := handle(t, newServer(testConfig()), in, firstIP)
	if out != again {
		t.Errorf("a repeated request got another answer\n%q\n%q", out, again)
	}
	if to != firstCore.Addr || event != (Event{Answered500, Originating, "INVITE"}) {
		t.Errorf("event %+v to %v", event, to)
	}
	tag := strings.TrimPrefix(strings.Join(headerLines(out, "to"), "|"), "<tel:+4930123456>;tag=")
	if len(tag) != 32 {
		t.Fatalf("To %q has no computed tag", headerLines(out, "to"))
	}
	want := "SIP/2.0 500 Server Internal Error\r\n" + topVia +
		"Via: SIP/2.0/UDP pcscf.ims.example:5060;received=192.0.2.9;rport=5060;branch=z9hG4bKpc1;x=\"a,b;c\"\r\n" +
		"v: SIP/2.0/UDP [2001:db8::1]:5062;branch=z9hG4bKue1;rport\r\n" +
		"f: Alice Example <sip:+4930999@ims.example>;tag=a1\r\nto: <tel:+4930123456>;tag=" + tag + "\r\n" +
		"Call-ID: 5f2b-call@2001:db8::1\r\nCSeq: 1  INVITE\r\nContent-Length: 0\r\n\r\n"
	if out != want {
		t.Errorf("answer\n got: %q\nwant: %q", out, want)
	}
	other, _, _ := handle(t, newServer(testConfig()), strings.Replace(in, inBranch, inBranch+"x", 1), firstIP)
	if strings.Contains(other, tag) {
		t.Error("another incoming branch got the same tag")
	}
}

func TestAnAnswerKeepsATagThatIsThere(t *testing.T) {
	in := strings.Replace(request("INVITE", "sip:b@ims.example", ""), "To: <sip:+4930123456@ims.example>", "To: <sip:+4930123456@ims.example;tag=uri> ; Tag=b2", 1)
	out, _, _ := handle(t, newServer(testConfig()), in, firstIP)
	if got := headerLines(out, "To"); len(got) != 1 || got[0] != "<sip:+4930123456@ims.example;tag=uri> ; Tag=b2" {
		t.Errorf("To %q", got)
	}
}

// Without one of these headers no valid answer can be written.
func TestNoAnswerWithoutTheHeadersItNeeds(t *testing.T) {
	for _, line := range []string{"From: <sip:+4930999@ims.example>;tag=a1\r\n", "To: <sip:+4930123456@ims.example>\r\n", "Call-ID: call-1\r\n", "CSeq: 7 INVITE\r\n"} {
		in := request("INVITE", "sip:b@ims.example", "")
		if !strings.Contains(in, line) {
			t.Fatalf("the fixture lacks %q", line)
		}
		out, _, event := handle(t, newServer(testConfig()), strings.Replace(in, line, "", 1), firstIP)
		wantDropped(t, out, event, Event{DroppedMalformed, DirectionUnknown, "INVITE"})
	}
	in := strings.Replace(request("INVITE", "sip:b@ims.example", ""), "To: <sip:+4930123456@ims.example>", "To: <sip:b", 1)
	out, _, event := handle(t, newServer(testConfig()), in, firstIP)
	wantDropped(t, out, event, Event{DroppedMalformed, DirectionUnknown, "INVITE"})
}

func TestStatusRequests(t *testing.T) {
	const all4, all6, one, std = "0.0.0.0:5090", "[::]:5090", "192.0.2.50:5090", "192.0.2.50:5060"
	core := coreRoute
	for name, tc := range map[string]struct {
		listen, uri, routes string
		want                Result
	}{
		"name":                         {one, "sip:as.ims.example:5090", "", Answered200},
		"name, other case, user":       {one, "sip:ping@AS.ims.example:5090;transport=udp", "", Answered200},
		"own Route entry":              {one, "sip:as.ims.example:5090", ownRoute, Answered200},
		"count is 0":                   {one, "sip:as.ims.example:5090", "Max-Forwards: 0\r\n", Answered200},
		"listener address":             {one, "sip:192.0.2.50:5090", "", Answered200},
		"standard port":                {std, "sip:as.ims.example", "", Answered200},
		"any address, all IPv4":        {all4, "sip:198.51.100.7:5090", "", Answered200},
		"any address, all IPv6":        {all6, "sip:[2001:db8::7]:5090", "", Answered200},
		"any address, one listener":    {one, "sip:198.51.100.7:5090", "", Answered500},
		"other name, all":              {all4, "sip:other.example:5090", "", Answered500},
		"other port":                   {one, "sip:as.ims.example:5091", "", Answered500},
		"no port":                      {one, "sip:as.ims.example", "", Answered500},
		"other scheme":                 {one, "tel:+4930", "", Answered500},
		"a further Route entry":        {one, "sip:as.ims.example:5090", ownRoute + core, ForwardedRequest},
		"only a foreign Route entry":   {one, "sip:as.ims.example:5090", core, Answered500},
		"for a phone, through the AS":  {one, "sip:b@ims.example", ownRoute + core, ForwardedRequest},
		"for a phone, count is 0":      {one, "sip:b@ims.example", ownRoute + core + "Max-Forwards: 0\r\n", Answered483},
		"a Route entry of wrong shape": {one, "sip:as.ims.example:5090", "Route: <sip:x\r\n", Answered500},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig()
			cfg.Listen = netip.MustParseAddrPort(tc.listen)
			s := newServer(cfg)
			out, to, event := handle(t, s, request("OPTIONS", tc.uri, tc.routes), firstIP)
			if event != (Event{tc.want, DirectionUnknown, "OPTIONS"}) || to != firstCore.Addr {
				t.Fatalf("event %+v to %v, want %s", event, to, tc.want)
			}
			if tc.want == Answered200 && !strings.HasPrefix(out, "SIP/2.0 200 OK\r\n") {
				t.Errorf("answer %q", out)
			}
			s.Drain()
			want := tc.want
			if want == Answered200 {
				want = Answered503
			}
			out, _, event = handle(t, s, request("OPTIONS", tc.uri, tc.routes), firstIP)
			if event.Result != want {
				t.Errorf("while stopping: %+v, want %s", event, want)
			}
			if want == Answered503 && !strings.HasPrefix(out, "SIP/2.0 503 Service Unavailable\r\n") {
				t.Errorf("while stopping: answer %q", out)
			}
		})
	}
}

func TestOtherMethodsForTheASAreNoStatusRequests(t *testing.T) {
	if _, _, event := handle(t, newServer(testConfig()), request("REGISTER", "sip:as.ims.example:5090", ""), firstIP); event.Result != Answered500 {
		t.Errorf("event %+v, want 500", event)
	}
}
