// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"bytes"
	"net/netip"
	"regexp"
	"strings"
	"testing"
)

// Whatever arrives, the handler does not panic, gives the same result twice, sends only to the core server that sent
// the packet, and writes only messages that it can read again.
func FuzzHandlePacket(f *testing.F) {
	ringing := "SIP/2.0 180 Ringing\r\nVia: SIP/2.0/UDP as.ims.example:5090;branch=z9hG4bKa\r\n" + topVia + "CSeq: 1 INVITE\r\nContent-Length: 0\r\n\r\n"
	for _, seed := range []string{
		invite(), routed("ACK"), routed("CANCEL"), ringing, "", "\r\n\r\n",
		request("OPTIONS", "sip:as.ims.example:5090", ""), request("INVITE", "sip:b@ims.example", "Max-Forwards: 0\r\n"),
	} {
		f.Add([]byte(seed))
	}
	for _, routes := range wrongRoutes {
		f.Add([]byte(request("INVITE", "sip:b@ims.example", routes)))
	}
	for _, tc := range hostileInputs(f) {
		f.Add([]byte(tc.packet))
	}
	for _, packet := range legitimateInputs(f) {
		f.Add([]byte(packet))
	}
	f.Fuzz(func(t *testing.T, packet []byte) {
		s := newServer(testConfig())
		before := bytes.Clone(packet)
		out, to, event := s.handle(packet, addr(firstIP))
		if !bytes.Equal(before, packet) {
			t.Fatal("the packet was changed in place")
		}
		again, _, eventAgain := newServer(testConfig()).handle(packet, addr(firstIP))
		if !bytes.Equal(out, again) || event != eventAgain {
			t.Fatalf("not the same twice: %+v %+v", event, eventAgain)
		}
		sends := strings.HasPrefix(string(event.Result), "forwarded_") || strings.HasPrefix(string(event.Result), "answered_")
		if sends != (len(out) > 0) || event.Result == "" {
			t.Fatalf("event %+v with %d bytes", event, len(out))
		}
		if !sends {
			return
		}
		if to != firstCore.Addr {
			t.Fatalf("sent to %v", to)
		}
		sent, err := parseMessage(out)
		if err != nil {
			t.Fatalf("sent something that cannot be parsed: %v\n%q", err, out)
		}
		if event.Result != ForwardedRequest && event.Result != ForwardedResponse {
			return
		}
		received, err := parseMessage(packet)
		if err != nil {
			t.Fatal(err)
		}
		if sent.startLine != received.startLine || !bytes.Equal(sent.body, received.body) {
			t.Fatalf("start line or body changed\n%q\n%q", packet, out)
		}
		checkForwarded(t, string(out), event.Result == ForwardedRequest)
	})
}

// The second reader. It shares no code with the server: it reads the sent bytes the way a strict core would.
var (
	otherControl  = regexp.MustCompile(`[\x00-\x08\x0a-\x1f\x7f]`)
	coreRouteText = regexp.MustCompile(`^<(?i:sip):(?:[^\s"\\<>@:;?,/]+@)?([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(?::0*6060)?((?:;[^\s"\\<>@;?,%]+)+)>`)
)

func checkForwarded(t *testing.T, out string, isRequest bool) {
	t.Helper()
	head, _, found := strings.Cut(out, "\r\n\r\n")
	lines := strings.Split(head, "\r\n")
	if !found || otherControl.MatchString(strings.Join(lines, "")) {
		t.Fatalf("a control character was sent: %q", out)
	}
	if !isRequest {
		if !strings.HasPrefix(lines[0], "SIP/2.0 ") {
			t.Fatalf("no status line: %q", out)
		}
		return
	}
	if !regexp.MustCompile(`^[^ \x00-\x1f\x7f-\xff]+ [^ \x00-\x1f\x7f-\xff]+ SIP/2\.0$`).MatchString(lines[0]) {
		t.Fatalf("no request line: %q", out)
	}
	count, routes := map[string]int{}, []string(nil)
	for _, line := range lines[1:] {
		name, value, _ := strings.Cut(line, ":")
		name = strings.ToLower(strings.Trim(name, " \t"))
		count[name]++
		if name == "route" {
			routes = append(routes, strings.Trim(value, " \t"))
		}
	}
	if count["max-forwards"] != 1 || count["content-length"]+count["l"] > 1 || count["to"]+count["t"] > 1 || len(routes) == 0 {
		t.Fatalf("headers %v: %q", count, out)
	}
	m := coreRouteText.FindStringSubmatch(routes[0])
	if m == nil {
		t.Fatalf("the first Route is not plain: %q", out)
	}
	ip, err := netip.ParseAddr(strings.Trim(m[1], "[]"))
	if isCore := strings.EqualFold(m[1], firstCore.Name) || err == nil && ip.Unmap() == firstCore.Addr.Addr(); !isCore {
		t.Fatalf("the first Route names another host: %q", out)
	}
	loose := false
	for p := range strings.SplitSeq(strings.ToLower(m[2]), ";") {
		name, value, _ := strings.Cut(p, "=")
		loose = loose || name == "lr"
		if name == "maddr" || name == "transport" && value != "udp" {
			t.Fatalf("the first Route names another way: %q", out)
		}
	}
	if !loose {
		t.Fatalf("the first Route lacks lr: %q", out)
	}
}

func BenchmarkHandleCallSetup(b *testing.B) {
	s, packet, from := newServer(testConfig()), []byte(invite()), addr(firstIP)
	b.SetBytes(int64(len(packet)))
	b.ReportAllocs()
	for b.Loop() {
		if _, _, event := s.handle(packet, from); event.Result != ForwardedRequest {
			b.Fatal(event)
		}
	}
}
