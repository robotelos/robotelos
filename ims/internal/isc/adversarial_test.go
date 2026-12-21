// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"strings"
	"testing"
)

const (
	plainOwn  = "<sip:as.ims.example:5090;lr>"
	plainCore = "<sip:m@scscf.ims.example:6060;lr>"
	plainEvil = "<sip:evil.example;lr>"
)

func withRoutes(lines string) string {
	return request("INVITE", "sip:b@ims.example", lines+"Max-Forwards: 10\r\n")
}

// plainSetup is accepted as it is. Every hostile input below changes one thing in it.
func plainSetup() string {
	return withRoutes("Route: " + plainOwn + "\r\nRoute: " + plainCore + "\r\n")
}

func mustReplace(tb testing.TB, in, from, to string) string {
	tb.Helper()
	if !strings.Contains(in, from) {
		tb.Fatalf("the fixture lacks %q", from)
	}
	return strings.Replace(in, from, to, 1)
}

// responseWith returns a response with our Via entry on top.
func responseWith(startLine, ownVia string) string {
	return startLine + "\r\n" + ownVia + topVia + "CSeq: 1 INVITE\r\n\r\n"
}

const plainVia = "Via: SIP/2.0/UDP as.ims.example:5090;branch=z9hG4bKa\r\n"

type hostile struct {
	packet string
	want   Result
	method string
}

// hostileInputs are messages whose text another reader could understand in another way than we do.
func hostileInputs(tb testing.TB) map[string]hostile {
	tb.Helper()
	base := plainSetup()
	change := func(from, to string) string { return mustReplace(tb, base, from, to) }
	core := func(entry string) string { return withRoutes("Route: " + plainOwn + "\r\nRoute: " + entry + "\r\n") }
	own := func(entry string) string { return withRoutes("Route: " + entry + "\r\nRoute: " + plainCore + "\r\n") }
	const hops = "Max-Forwards: 10"
	const length = "Content-Length: 0\r\n\r\n"
	malformed := func(p string) hostile { return hostile{p, DroppedMalformed, ""} }
	refused := func(p string) hostile { return hostile{p, Answered500, "INVITE"} }
	return map[string]hostile{
		// Control characters.
		"bare LF before the routes":     malformed(change("Route: "+plainOwn, "X: a\nRoute: "+plainEvil+"\r\nRoute: "+plainOwn)),
		"bare LF in the start line":     malformed(change(" SIP/2.0\r\n", " SIP/2.0\nRoute:"+plainEvil+"\r\n")),
		"bare LF LF ends the headers":   malformed(change(hops, "X: a\n\nbody\n"+hops)),
		"NUL":                           malformed(change(hops, "X: a\x00b\r\n"+hops)),
		"DEL":                           malformed(change(hops, "X: a\x7fb\r\n"+hops)),
		"escape character":              malformed(change(hops, "X: a\x1bb\r\n"+hops)),
		"bare CR":                       malformed(change(hops, "X: a\rRoute: x\r\n"+hops)),
		"CR CR LF":                      malformed(change(hops, "X: a\r\r\n"+hops)),
		"bare LF in a response":         malformed(responseWith("SIP/2.0 200 OK", "X: a\nVia: x\r\n"+plainVia)),
		"first header line is a folded": malformed(change("Via: SIP", " Via: SIP")),
		// Start line.
		"other SIP version":              malformed(change(" SIP/2.0\r\n", " SIP/3.0\r\n")),
		"SIPX":                           malformed(change(" SIP/2.0\r\n", " SIPX\r\n")),
		"lower case version":             malformed(change(" SIP/2.0\r\n", " sip/2.0\r\n")),
		"TAB in the request line":        malformed(change("INVITE sip:b", "INVITE\tx sip:b")),
		"TAB in the request URI":         malformed(change("sip:b@", "sip:b\tc@")),
		"three spaces":                   malformed(change(" SIP/2.0\r\n", " x SIP/2.0\r\n")),
		"no ASCII in the request URI":    malformed(change("sip:b@", "sip:\u00fc@")),
		"method is no token":             malformed(change("INVITE sip", "INV@TE sip")),
		"response of another version":    malformed(responseWith("SIP/3.0 200 OK", plainVia)),
		"response with a lower version":  malformed(responseWith("sip/2.0 200 OK", plainVia)),
		"response without a space":       malformed(responseWith("SIP/2.0 200", plainVia)),
		"response with a long status":    malformed(responseWith("SIP/2.0 2000 OK", plainVia)),
		"response with a strange status": malformed(responseWith("SIP/2.0 2x0 OK", plainVia)),
		// Header names and headers that may stand only once.
		"long s in Max-Forwards":     malformed(change(hops, "Max-Forward\u017f: 10\r\nMax-Forwards: 0")),
		"no-break space in a name":   malformed(change(hops, hops+"\r\nRoute\u00a0: "+plainEvil)),
		"empty name":                 malformed(change(hops, hops+"\r\n: x")),
		"two Max-Forwards":           malformed(change(hops, hops+"\r\nmax-forwards: 0")),
		"two Content-Length":         malformed(change(length, "Content-Length: 9\r\nContent-Length: 3\r\n\r\nabcdefghi")),
		"two equal Content-Length":   malformed(change(length, "Content-Length: 0\r\nContent-Length: 0\r\n\r\n")),
		"compact Content-Length too": malformed(change(length, "l: 9\r\nContent-Length: 0\r\n\r\nabcdefghi")),
		"two Call-ID":                malformed(change(hops, hops+"\r\ni: other")),
		"two CSeq":                   malformed(change(hops, hops+"\r\nCSeq: 8 INVITE")),
		"two From":                   malformed(change(hops, hops+"\r\nf: <sip:x@ims.example>")),
		"two To":                     malformed(change(hops, hops+"\r\nt: <sip:x@ims.example>")),
		"two To in a response":       malformed(mustReplace(tb, responseWith("SIP/2.0 200 OK", plainVia), "CSeq", "To: <sip:a>\r\nTo: <sip:b>\r\nCSeq")),
		// Empty list entries.
		"comma after the own route":   malformed(own(plainOwn + ",")),
		"comma before the own route":  malformed(own(", " + plainOwn)),
		"two commas between routes":   malformed(withRoutes("Route: " + plainOwn + ", ," + plainCore + "\r\n")),
		"empty Route header":          malformed(withRoutes("Route:\r\nRoute: " + plainOwn + "\r\nRoute: " + plainCore + "\r\n")),
		"empty second Route header":   malformed(withRoutes("Route: " + plainOwn + "\r\nRoute: \r\nRoute: " + plainCore + "\r\n")),
		"comma after our Via":         malformed(responseWith("SIP/2.0 200 OK", strings.TrimSuffix(plainVia, "\r\n")+",\r\n")),
		"empty Via in a request":      malformed(change(topVia, "Via:\r\n")),
		"empty Via before ours":       malformed(responseWith("SIP/2.0 200 OK", "Via:\r\n"+plainVia)),
		"comma after the Via of core": malformed(change(topVia, strings.TrimSuffix(topVia, "\r\n")+" ,\r\n")),
		// Route entries.
		"two quoted names":              refused(core("\"x\" \"" + plainCore + "\" " + plainEvil)),
		"escaped quote in a name":       refused(core("\"a\\\\\" " + plainCore + ";x=\" " + plainEvil)),
		"display name on the core":      refused(core("\"core\" " + plainCore)),
		"token name on the core":        refused(core("core " + plainCore)),
		"display name on the AS":        refused(own("\"AS\" " + plainOwn)),
		"maddr in an open quote":        refused(core("<sip:scscf.ims.example:6060;lr;x=\";maddr=192.0.2.66>")),
		"transport in an open quote":    refused(core("<sip:scscf.ims.example:6060;lr;x=\";transport=tcp>")),
		"transport twice":               refused(core("<sip:scscf.ims.example:6060;lr;transport=tcp;transport=udp>")),
		"transport twice, other case":   refused(core("<sip:scscf.ims.example:6060;lr;transport=udp;Transport=udp>")),
		"maddr without a value":         refused(core("<sip:scscf.ims.example:6060;lr;maddr>")),
		"long s in the host":            refused(core("<sip:\u017fcscf.ims.example:6060;lr>")),
		"quote in the own route":        refused(withRoutes("Route: <sip:as.ims.example:5090;lr;x=\">," + plainEvil + ",<sip:z\">," + plainCore + "\r\n")),
		"quote after the own route":     refused(withRoutes("Route: " + plainOwn + ";x=\"," + plainEvil + ",\"," + plainCore + "\r\n")),
		"backslash after the own route": refused(own(plainOwn + ";x=\\")),
		"bracket after the own route":   refused(own(plainOwn + " " + plainEvil)),
		"quote in the core route":       refused(withRoutes("Route: " + plainOwn + ",<sip:scscf.ims.example:6060;lr;x=\">," + plainEvil + "\r\n")),
		"at sign in a parameter":        refused(core("<sip:evil.example;x=@scscf.ims.example:6060;lr>")),
		"second at sign":                refused(core("<sip:a@evil.example@scscf.ims.example:6060;lr>")),
		"at sign in a URI header":       refused(core("<sip:scscf.ims.example:6060;lr?x=@evil.example>")),
		"URI header":                    refused(core("<sip:scscf.ims.example:6060;lr?x=y>")),
		"slashes":                       refused(core("<sip://scscf.ims.example:6060;lr>")),
		"percent in a parameter name":   refused(core("<sip:scscf.ims.example:6060;lr;%6daddr=192.0.2.66>")),
		"password":                      refused(core("<sip:a:b@scscf.ims.example:6060;lr>")),
		"empty user":                    refused(core("<sip:@scscf.ims.example:6060;lr>")),
		"space in the URI":              refused(core("<sip:scscf.ims.example:6060 ;lr>")),
		"space before the URI":          refused(core("< sip:scscf.ims.example:6060;lr>")),
		"empty parameter":               refused(core("<sip:scscf.ims.example:6060;;lr>")),
		"empty parameter value":         refused(core("<sip:scscf.ims.example:6060;lr=>")),
		"empty port":                    refused(core("<sip:scscf.ims.example:;lr>")),
		"port 0":                        refused(core("<sip:scscf.ims.example:0;lr>")),
		"six digits in the port":        refused(core("<sip:scscf.ims.example:006060;lr>")),
		"IPv4 address in brackets":      refused(core("<sip:[192.0.2.10]:6060;lr>")),
		"IPv6 bracket left open":        refused(strings.ReplaceAll(withRoutes("Route: <sip:[::ffff:192.0.2.10;lr>\r\n"), "Route: <sip", "Route: "+plainOwn+"\r\nRoute: <sip")),
		"text after the address":        refused(core("<sip:[::ffff:192.0.2.10]x:6060;lr>")),
		"another scheme":                refused(core("<tel:scscf.ims.example:6060;lr>")),
		"zone in the address":           refused(core("<sip:[::ffff:192.0.2.10%251]:6060;lr>")),
		"open bracket":                  refused(core("<sip:scscf.ims.example:6060;lr")),
		"foreign route with a space":    refused(withRoutes("Route : " + plainEvil + "\r\nRoute: " + plainOwn + "\r\nRoute: " + plainCore + "\r\n")),
		// A Via that names another host in letters that only Unicode folds.
		"long s in our Via": {responseWith("SIP/2.0 200 OK", strings.Replace(plainVia, "as.", "a\u017f.", 1)), DroppedVia, "INVITE"},
	}
}

func TestHostileInputsAreNotForwarded(t *testing.T) {
	if out, _, event := handle(t, newServer(testConfig()), plainSetup(), firstIP); event.Result != ForwardedRequest {
		t.Fatalf("the unchanged message: %+v %q", event, out)
	}
	for name, tc := range hostileInputs(t) {
		t.Run(name, func(t *testing.T) {
			out, _, event := handle(t, newServer(testConfig()), tc.packet, firstIP)
			if event.Result != tc.want || tc.method != "" && event.Method != tc.method {
				t.Errorf("event %+v, want %s; sent %q", event, tc.want, out)
			}
		})
	}
}

// The host is also compared with the configured one. The reader refuses a strange host by itself.
func TestTheRouteReaderRefusesAStrangeHost(t *testing.T) {
	for _, host := range []string{"\u017fcscf.ims.example", "scscf_1.example", "a%41.example", "a/b", ""} {
		if uri, ok := readRoute("<sip:" + host + ";lr>"); ok {
			t.Errorf("host %q was read as %+v", host, uri)
		}
	}
}

// legitimateInputs look unusual but must pass.
func legitimateInputs(tb testing.TB) map[string]string {
	tb.Helper()
	change := func(from, to string) string { return mustReplace(tb, plainSetup(), from, to) }
	core := func(entry string) string { return withRoutes("Route: " + plainOwn + "\r\nRoute: " + entry + "\r\n") }
	list := func(separator string) string {
		return withRoutes("Route: " + plainOwn + separator + plainCore + "\r\n")
	}
	return map[string]string{
		"UTF-8 display names":            mustReplace(tb, change("From: <", "From: \"J\u00fcrgen \u0141\" <"), "To: <", "To: Zo\u00eb <"),
		"folded header":                  change("Max-Forwards", "Subject: one\r\n\ttwo\r\n three\r\nMax-Forwards"),
		"folded Route":                   withRoutes("Route:\r\n " + plainOwn + ",\r\n\t" + plainCore + "\r\n"),
		"mark as the user and orig":      core("<sip:token@scscf.ims.example:6060;lr;orig>"),
		"lr with a value":                core("<sip:token@scscf.ims.example:6060;lr=on>"),
		"mark with parameters":           core("<sip:iscmark@scscf.ims.example:6060;lr;s=1;h=0;d=0;a=7369703a>"),
		"lr twice":                       withRoutes("Route: <sip:as.ims.example:5090;lr;lr>\r\nRoute: " + plainCore + "\r\n"),
		"scheme in upper case":           core("<SIP:scscf.ims.example:6060;lr>"),
		"comma and space":                list(", "),
		"comma and TAB":                  list("\t,\t"),
		"comma alone":                    list(","),
		"parameters after the AS":        list(";x=y, "),
		"parameters after the core":      core(plainCore + ";x=\"a, b\""),
		"further Route with a name":      core(plainCore + "\r\nRoute: \"next\" <sip:next.example;lr>"),
		"space before the colon":         change("Route: ", "Route : "),
		"repeated Via":                   change("From: ", "Via: SIP/2.0/UDP a.example;branch=z9hG4bK1\r\nVia: SIP/2.0/UDP b.example;branch=z9hG4bK2\r\nFrom: "),
		"repeated Record-Route":          change("From: ", "Record-Route: <sip:a.example;lr>\r\nRecord-Route: <sip:b.example;lr>\r\nFrom: "),
		"repeated P-Asserted-Identity":   change("From: ", "P-Asserted-Identity: <sip:a@ims.example>\r\nP-Asserted-Identity: <tel:+49301>\r\nFrom: "),
		"control characters in the body": mustReplace(tb, plainSetup(), "Content-Length: 0\r\n\r\n", "Content-Length: 5\r\n\r\n\x00\n\r\x7f\x01"),
		"spaces in the Via":              change("Via: SIP/2.0/UDP ", "Via: SIP / 2.0 / UDP "),
		"reason that starts with SIP":    responseWith("SIP/2.0 480 SIP-unavailable", plainVia),
		"empty reason":                   responseWith("SIP/2.0 200 ", plainVia),
		"reason in UTF-8":                responseWith("SIP/2.0 486 Besetzt \u00fc", plainVia),
	}
}

func TestUnusualButValidInputsAreForwarded(t *testing.T) {
	for name, packet := range legitimateInputs(t) {
		t.Run(name, func(t *testing.T) {
			out, _, event := handle(t, newServer(testConfig()), packet, firstIP)
			if event.Result != ForwardedRequest && event.Result != ForwardedResponse {
				t.Fatalf("event %+v, want it forwarded; sent %q", event, out)
			}
			startLine, _, _ := strings.Cut(packet, "\r\n")
			_, body, _ := strings.Cut(packet, "\r\n\r\n")
			if !strings.HasPrefix(out, startLine+"\r\n") || !strings.HasSuffix(out, "\r\n\r\n"+body) {
				t.Errorf("start line or body changed: %q", out)
			}
		})
	}
}

// SIP methods are case-sensitive, so "ack" is an unknown method and not the ACK.
func TestTheMethodIsComparedByteForByte(t *testing.T) {
	_, _, event := handle(t, newServer(testConfig()), mustReplace(t, plainSetup(), "INVITE sip", "ack sip"), firstIP)
	if event != (Event{ForwardedRequest, DirectionUnknown, "other"}) {
		t.Errorf("right routes: %+v", event)
	}
	_, _, event = handle(t, newServer(testConfig()), mustReplace(t, request("INVITE", "sip:b@ims.example", ""), "INVITE sip", "ack sip"), firstIP)
	if event != (Event{Answered500, DirectionUnknown, "other"}) {
		t.Errorf("wrong routes: %+v, want the answer that an ACK does not get", event)
	}
	_, _, event = handle(t, newServer(testConfig()), request("options", "sip:as.ims.example:5090", ""), firstIP)
	if event.Result != Answered500 {
		t.Errorf("options: %+v, want no status answer", event)
	}
}

// The core confirms our 483 or 500 with an ACK that has the branch of the request and our tag. It ends here, whatever
// its routes and its count say.
func TestTheACKForOurOwnAnswerIsNotForwarded(t *testing.T) {
	for name, headers := range map[string]string{
		"483": ownRoute + coreRoute + "Max-Forwards: 0\r\n",
		"500": coreRoute,
	} {
		answered, _, event := handle(t, newServer(testConfig()), request("INVITE", "sip:b@ims.example", headers), firstIP)
		if !strings.HasPrefix(string(event.Result), "answered_") {
			t.Fatalf("%s: event %+v", name, event)
		}
		to := headerLines(answered, "To")[0]
		for route, ackHeaders := range map[string]string{
			"right routes": ownRoute + coreRoute + "Max-Forwards: 70\r\n", "no routes": "", "no hops left": ownRoute + coreRoute + "Max-Forwards: 0\r\n",
		} {
			ack := mustReplace(t, request("ACK", "sip:b@ims.example", ackHeaders), "To: <sip:+4930123456@ims.example>", "To: "+to)
			// Another instance recognizes it too.
			out, _, event := handle(t, newServer(testConfig()), ack, firstIP)
			wantDropped(t, out, event, Event{DroppedOwnACK, DirectionUnknown, "ACK"})
			other := mustReplace(t, ack, inBranch, inBranch+"x")
			if _, _, event = handle(t, newServer(testConfig()), other, firstIP); event.Result == DroppedOwnACK {
				t.Errorf("%s, %s: the ACK of another branch was taken for ours", name, route)
			}
		}
	}
	noTo := mustReplace(t, routed("ACK"), "To: <sip:+4930123456@ims.example>\r\n", "")
	if _, _, event := handle(t, newServer(testConfig()), noTo, firstIP); event.Result != ForwardedRequest {
		t.Errorf("an ACK without To: %+v", event)
	}
	// The same headers on another method are no ACK.
	answered, _, _ := handle(t, newServer(testConfig()), request("INVITE", "sip:b@ims.example", ""), firstIP)
	bye := mustReplace(t, routed("BYE"), "To: <sip:+4930123456@ims.example>", "To: "+headerLines(answered, "To")[0])
	if _, _, event := handle(t, newServer(testConfig()), bye, firstIP); event.Result != ForwardedRequest {
		t.Errorf("BYE: %+v", event)
	}
}

func TestTheToTagIsReadLikeTheCoreReadsIt(t *testing.T) {
	for name, tc := range map[string]struct {
		to     string
		tagged bool
	}{
		"in a quoted parameter":  {`<sip:b@ims.example>;x="a;tag=1"`, false},
		"after an escaped quote": {`<sip:b@ims.example>;x="a\";tag=1"`, false},
		"in the URI":             {`<sip:b@ims.example;tag=1>`, false},
		"in the display name":    {`"b;tag=1" <sip:b@ims.example>`, false},
		"bracket in the name":    {`"<b>;tag=1" <sip:b@ims.example>`, false},
		"in another name":        {`<sip:b@ims.example>;xtag=1`, false},
		"after a quoted one":     {`<sip:b@ims.example>;x="a";tag=1`, true},
		"without brackets":       {`sip:b@ims.example;tag=1`, true},
		"spaces and case":        {`<sip:b@ims.example> ; TAG = 1`, true},
	} {
		in := mustReplace(t, request("INVITE", "sip:b@ims.example", ""), "<sip:+4930123456@ims.example>", tc.to)
		out, _, event := handle(t, newServer(testConfig()), in, firstIP)
		got := headerLines(out, "To")
		if event.Result != Answered500 || len(got) != 1 || !strings.HasPrefix(got[0], tc.to) {
			t.Errorf("%s: %+v, To %q", name, event, got)
			continue
		}
		if tagged := got[0] == tc.to; tagged != tc.tagged {
			t.Errorf("%s: To %q, want a tag of ours: %v", name, got[0], !tc.tagged)
		}
	}
	for _, to := range []string{`<sip:b`, `"b <sip:b@ims.example>`, `<sip:b@ims.example>;x="a`, ``} {
		in := mustReplace(t, request("INVITE", "sip:b@ims.example", ""), "<sip:+4930123456@ims.example>", to)
		if _, _, event := handle(t, newServer(testConfig()), in, firstIP); event.Result != DroppedMalformed {
			t.Errorf("To %q: %+v", to, event)
		}
	}
}

// heavyInputs fill a whole packet with the smallest units of one kind.
func heavyInputs(tb testing.TB) map[string]hostile {
	tb.Helper()
	fill := func(packet, before, unit string) string {
		return mustReplace(tb, packet, before, strings.Repeat(unit, (65500-len(packet))/len(unit))+before)
	}
	route := func(entry string) string { return mustReplace(tb, routed("INVITE"), ownRoute, "Route: "+entry+"\r\n") }
	return map[string]hostile{
		"headers":       {fill(routed("INVITE"), "Max-F", "a:\r\n"), ForwardedRequest, "INVITE"},
		"To headers":    {fill(request("INVITE", "sip:b@ims.example", ""), "Call-ID", "t:a:b\r\n"), DroppedMalformed, ""},
		"Via headers":   {fill(routed("INVITE"), "Max-F", "v:a\r\n"), ForwardedRequest, "INVITE"},
		"commas":        {route(strings.Repeat(",", 64000)), DroppedMalformed, ""},
		"folded lines":  {mustReplace(tb, routed("INVITE"), "Max-F", "X: a\r\n"+strings.Repeat(" \r\n", 21000)+"Max-F"), ForwardedRequest, "INVITE"},
		"parameters":    {route("<sip:as.ims.example:5090;lr" + strings.Repeat(";a", 32000) + ">"), ForwardedRequest, "INVITE"},
		"quotes in Via": {mustReplace(tb, routed("INVITE"), topVia, "Via: SIP/2.0/UDP 1.1.1.1"+strings.Repeat(`;a=""`, 10000)+"\r\n"), DroppedVia, "INVITE"},
	}
}

func TestPacketsFullOfOneThing(t *testing.T) {
	for name, tc := range heavyInputs(t) {
		t.Run(name, func(t *testing.T) {
			_, _, event := handle(t, newServer(testConfig()), tc.packet, firstIP)
			if event.Result != tc.want || tc.method != "" && event.Method != tc.method {
				t.Errorf("event %+v, want %s", event, tc.want)
			}
		})
	}
}

func TestHostileInputsOverUDP(t *testing.T) {
	as, core := listenOn(t, "udp4", "127.0.0.1:0"), listenOn(t, "udp4", "127.0.0.1:0")
	rec := serve(t, Config{Host: asHost, Listen: boundTo(as), Peers: []Peer{{"scscf", boundTo(core)}}}, as)
	plain := setup(boundTo(as), boundTo(core), "scscf")
	send(t, core, mustReplace(t, plain, "Route: <sip:as", "X: a\nRoute: "+plainEvil+"\r\nRoute: <sip:as"), boundTo(as))
	if ev := rec.next(t); ev.Result != DroppedMalformed {
		t.Errorf("bare LF: %+v", ev)
	}
	nothingWaits(t, core)
	hidden := mustReplace(t, plain, "Route: <sip:mark@", "Route: \"x\" \"<sip:mark@")
	send(t, core, mustReplace(t, hidden, ";lr>\r\nMax", ";lr>\" "+plainEvil+"\r\nMax"), boundTo(as))
	if got, _ := receive(t, core); !strings.HasPrefix(got, "SIP/2.0 500 ") {
		t.Errorf("hidden core route: got %q", got)
	}
}
