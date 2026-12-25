// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"
)

// everyRegister runs a registration through each kind of REGISTER and returns them: initial, after a 423, authenticated, refresh,
// authenticated refresh and de-REGISTER. The registrar echoes the Contact of each in its 200.
func everyRegister(t *testing.T, cfg Config, p *sipPeer) []message {
	t.Helper()
	reg := newRegistrar(t, p, statusWith("423 Interval Too Brief", "Min-Expires: 700000"), challenge(testNonce(1)), registered(60),
		challenge(testNonce(2)), renewed(60), func(m message) (string, bool) {
			return regReply(m, "200 OK", "Contact: "+m.get("Contact")+";expires=0"), false
		})
	phone, clock := phoneWith(t, cfg)
	register(t, phone)
	if d := clock.elapse(t); d != 30*time.Second {
		t.Fatalf("the refresh waited %v, want half of the 60 s of the echoed Contact", d)
	}
	reg.await(5)
	clock.nextWait(t) // the refresh was taken
	if s := phone.Registration().State; s != Registered {
		t.Fatalf("state %v after the refresh, want Registered", s)
	}
	if err := phone.Unregister(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := reg.received()
	if len(got) != 6 {
		t.Fatalf("%d REGISTER, want 6", len(got))
	}
	return got
}

var varying = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`branch=[^;\n]+`), "branch=B"},
	{regexp.MustCompile(`tag=[A-Z2-7]+`), "tag=T"},
	{regexp.MustCompile(`Call-ID: [A-Z2-7]+@`), "Call-ID: C@"},
	{regexp.MustCompile(`<sip:[A-Z2-7]+@127`), "<sip:U@127"},
	{regexp.MustCompile(`127\.0\.0\.1:\d+`), "127.0.0.1:P"},
	{regexp.MustCompile(`cnonce="[^"]*"`), `cnonce="N"`},
	{regexp.MustCompile(`response="[0-9a-f]+"`), `response="R"`},
}

// normalised is m without what differs from run to run.
func normalised(m message) string {
	var b strings.Builder
	b.WriteString(m.line + "\n")
	for _, h := range m.headers {
		b.WriteString(h.name + ": " + h.value + "\n")
	}
	s := b.String() + m.body
	for _, v := range varying {
		s = v.re.ReplaceAllString(s, v.with)
	}
	return s
}

func TestWithoutAFeatureTagTheRegisterIsUnchanged(t *testing.T) {
	p := newSIPPeer(t)
	got := everyRegister(t, subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}}), p)
	empty := `Digest username="alice@ims.example", realm="ims.example", nonce="", uri="sip:ims.example", response="", algorithm=AKAv1-MD5`
	answered := func(n byte) string {
		return `Digest username="alice@ims.example", realm="ims.example", nonce="` + testNonce(n) +
			`", uri="sip:ims.example", response="R", algorithm=AKAv1-MD5, qop=auth, nc=00000001, cnonce="N"`
	}
	for i, want := range []struct {
		expires int
		auth    string
	}{{600000, empty}, {700000, empty}, {700000, answered(1)}, {700000, empty}, {700000, answered(2)}, {0, empty}} {
		wantText := fmt.Sprintf("REGISTER sip:ims.example SIP/2.0\nVia: SIP/2.0/UDP 127.0.0.1:P;rport;branch=B;keep\nMax-Forwards: 70\n"+
			"From: <sip:alice@ims.example>;tag=T\nTo: <sip:alice@ims.example>\nCall-ID: C@robotelos-softphone\nCSeq: %d REGISTER\n"+
			"Contact: <sip:U@127.0.0.1:P>\nExpires: %d\nSupported: path\nAuthorization: %s\nContent-Length: 0\n", i+1, want.expires, want.auth)
		if text := normalised(got[i]); text != wantText {
			t.Errorf("REGISTER %d:\n%s\nwant:\n%s", i+1, text, wantText)
		}
	}
}

func TestEveryRegisterCarriesTheFeatureTag(t *testing.T) {
	for _, c := range []struct {
		name string
		tag  FeatureTag
		want string
	}{
		{
			"with a value",
			FeatureTag{Name: "+g.3gpp.icsi-ref", Value: "urn%3Aurn-7%3A3gpp-service.ims.icsi.mmtel"},
			`;+g.3gpp.icsi-ref="urn%3Aurn-7%3A3gpp-service.ims.icsi.mmtel"`,
		},
		{"without a value", FeatureTag{Name: "+sip.instance-x!'.%"}, ";+sip.instance-x!'.%"},
		{"with every value character", FeatureTag{Name: "+a", Value: "aZ09-.%*_+`'~"}, ";+a=\"aZ09-.%*_+`'~\""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newSIPPeer(t)
			cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
			cfg.FeatureTag = c.tag
			for i, m := range everyRegister(t, cfg, p) {
				contact := m.get("Contact")
				uri, params, _ := strings.Cut(contact, ">")
				if len(m.all("Contact")) != 1 || !strings.HasPrefix(uri, "<sip:") || strings.Contains(uri, ";") || params != c.want {
					t.Errorf("REGISTER %d with Contact %q, want the parameters %q", i+1, contact, c.want)
				}
			}
		})
	}
}

func TestOnlyTheRegisterCarriesTheFeatureTag(t *testing.T) {
	p := newSIPPeer(t)
	reg := newRegistrar(t, p, challenge(testNonce(1)), registered(600))
	cfg := subscriberConfig(p, &fakeAKA{replies: []akaReply{resReply(t)}})
	cfg.FeatureTag = FeatureTag{Name: "+x.tag", Value: "v"}
	phone, _ := phoneWith(t, cfg)
	register(t, phone)
	call := dial(t, phone)
	p.await("SUBSCRIBE", 1)
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	plain, _, _ := strings.Cut(reg.received()[0].get("Contact"), ";")
	for _, method := range []string{"INVITE", "SUBSCRIBE", "ACK", "BYE"} {
		contact := p.await(method, 1)[0].get("Contact")
		required := method == "INVITE" || method == "SUBSCRIBE"
		if contact != plain && (required || contact != "") {
			t.Errorf("%s with Contact %q, want %q", method, contact, plain)
		}
	}
}

func TestNewChecksTheFeatureTag(t *testing.T) {
	p := newSIPPeer(t)
	refused := []FeatureTag{{Value: "v"}}
	for _, name := range []string{"x", "+", "+1a", "++a", "+a b", "+a;b", "+a=b", "+a_b", "+a*", "+a\r\nVia: x", `+a"`, "+a,b", "+a>", "+ä", "+aä"} {
		refused = append(refused, FeatureTag{Name: name})
	}
	for _, c := range "!:\"\\<>,; =/?@\t\r\n\x00\x7fä" {
		refused = append(refused, FeatureTag{Name: "+a", Value: "v" + string(c)})
	}
	for _, tag := range refused {
		cfg := subscriberConfig(p, &fakeAKA{})
		cfg.FeatureTag = tag
		if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "FeatureTag") {
			t.Errorf("FeatureTag %q: %v, want it refused", tag, err)
		}
	}
	handed := Config{
		Bind: netip.MustParseAddrPort("127.0.0.1:0"), Proxy: netip.MustParseAddrPort("127.0.0.1:5060"),
		Identity: testIMPU, FeatureTag: FeatureTag{Name: "+a"},
	}
	if _, err := New(handed); err == nil || !strings.Contains(err.Error(), "needs a Subscriber") {
		t.Errorf("a FeatureTag without a Subscriber: %v", err)
	}
}
