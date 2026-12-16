// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

const (
	asHost    = "as.ims.example"
	firstIP   = "192.0.2.10"
	secondIP  = "192.0.2.20"
	inBranch  = "z9hG4bKcf1.6b2a7c11d0e1f2a3b4c5d6e7f8091a2b.0"
	sdpBody   = "v=0\r\no=- 3725 3725 IN IP6 2001:db8::1\r\ns=-\r\nc=IN IP6 2001:db8::1\r\nt=0 0\r\nm=audio 49152 RTP/AVP 104 96\r\na=rtpmap:104 AMR-WB/16000/1\r\na=fmtp:104 mode-change-capability=2;max-red=0\r\na=sendrecv\r\n"
	ownRoute  = "Route: <sip:orig@as.ims.example:5090;transport=udp;lr>\r\n"
	coreRoute = "Route: <sip:iscmark-4711@scscf.ims.example:6060;lr;s=1;h=0;d=0;a=7369703a6f726967>\r\n"
	topVia    = "Via: SIP/2.0/UDP 192.0.2.10:6060;branch=" + inBranch + "\r\n"
)

var (
	firstCore  = Peer{Name: "scscf.ims.example", Addr: netip.MustParseAddrPort(firstIP + ":6060")}
	secondCore = Peer{Name: "scscf2.ims.example", Addr: netip.MustParseAddrPort(secondIP + ":6061")}
)

func testConfig() Config {
	return Config{Host: asHost, Listen: netip.MustParseAddrPort("192.0.2.50:5090"), Peers: []Peer{firstCore, secondCore}}
}

type events struct {
	messages   []Event
	readErrors int
}

func (e *events) Message(ev Event) { e.messages = append(e.messages, ev) }
func (e *events) ReadError()       { e.readErrors++ }

func newServer(cfg Config) *Server { return New(cfg, nil, &events{}) }

// invite is a call setup as an S-CSCF sends it over ISC. The spellings are deliberately not the ones a SIP library
// would choose: a compact name, a Contact and a From without the usual form, odd spaces and letter case, an unknown
// header, a parameter in quotes with a comma and a semicolon, a repeated parameter.
func invite() string {
	return "INVITE sip:+4930123456;phone-context=ims.example@ims.example;user=phone;x=1;x=2 SIP/2.0\r\n" +
		"Record-Route: <sip:mo@scscf.ims.example:6060;lr=on;ftag=a1;did=3f.b1>,<sip:mo@pcscf.ims.example;lr=on>\r\n" +
		topVia +
		"Via: SIP/2.0/UDP pcscf.ims.example:5060;received=192.0.2.9;rport=5060;branch=z9hG4bKpc1;x=\"a,b;c\"\r\n" +
		"v: SIP/2.0/UDP [2001:db8::1]:5062;branch=z9hG4bKue1;rport\r\n" +
		ownRoute + coreRoute +
		"Max-Forwards: 67\r\n" +
		"f: Alice Example <sip:+4930999@ims.example>;tag=a1\r\n" +
		"to: <tel:+4930123456>\r\n" +
		"Call-ID: 5f2b-call@2001:db8::1\r\n" +
		"CSeq: 1  INVITE\r\n" +
		"Contact: sip:alice@192.0.2.1:5062;+sip.instance=\"<urn:gsma:imei:90420156-025763-0>\";+g.3gpp.icsi-ref=\"urn%3Aurn-7%3A3gpp-service.ims.icsi.mmtel\";audio\r\n" +
		"P-Asserted-Identity: \"Alice\" <sip:+4930999@ims.example>, <tel:+4930999>\r\n" +
		"P-Charging-Vector: icid-value=\"a-b-c\";icid-generated-at=192.0.2.9;orig-ioi=home.example\r\n" +
		"P-Access-Network-Info: 3GPP-E-UTRAN-FDD;utran-cell-id-3gpp=2620100010019B01;network-provided\r\n" +
		"P-Served-User: <sip:+4930999@ims.example>; sescase=orig; regstate=reg\r\n" +
		"Supported: 100rel,precondition , timer\r\n" +
		"X-Unknown-Vendor:   keep  THIS;as=\"it, is\"\r\n" +
		"x-empty:\r\n" +
		"Content-Type: application/sdp;charset=\"utf-8\"\r\n" +
		"Content-Length: " + strconv.Itoa(len(sdpBody)) + "\r\n" +
		"\r\n" + sdpBody
}

// request returns a small request with the given header lines after the Via.
func request(method, uri, headers string) string {
	return method + " " + uri + " SIP/2.0\r\n" + topVia + headers +
		"From: <sip:+4930999@ims.example>;tag=a1\r\nTo: <sip:+4930123456@ims.example>\r\nCall-ID: call-1\r\nCSeq: 7 " + method + "\r\n" +
		"Content-Length: 0\r\n\r\n"
}

func routed(method string) string {
	return request(method, "sip:+4930123456@ims.example", ownRoute+coreRoute+"Max-Forwards: 10\r\n")
}

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

func handle(tb testing.TB, s *Server, packet, source string) (string, netip.AddrPort, Event) {
	tb.Helper()
	out, to, event := s.handle([]byte(packet), addr(source))
	return string(out), to, event
}

var branchPattern = regexp.MustCompile(`^Via: SIP/2\.0/UDP as\.ims\.example:5090;branch=(z9hG4bK[0-9a-f]{32})$`)

// ownBranch returns the branch of the Via entry that the server put on line 2.
func ownBranch(tb testing.TB, out string) string {
	tb.Helper()
	lines := strings.Split(out, "\r\n")
	if len(lines) < 2 {
		tb.Fatalf("no message: %q", out)
	}
	m := branchPattern.FindStringSubmatch(lines[1])
	if m == nil {
		tb.Fatalf("second line %q is not the Via entry of the server", lines[1])
	}
	return m[1]
}

func headerLines(out, name string) []string {
	head, _, _ := strings.Cut(out, "\r\n\r\n")
	var lines []string
	for _, line := range strings.Split(head, "\r\n")[1:] {
		if n, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(n, name) {
			lines = append(lines, strings.TrimSpace(v))
		}
	}
	return lines
}

func wantDropped(t *testing.T, out string, event, want Event) {
	t.Helper()
	if out != "" {
		t.Errorf("sent %q, want nothing", out)
	}
	if event != want {
		t.Errorf("event %+v, want %+v", event, want)
	}
}
