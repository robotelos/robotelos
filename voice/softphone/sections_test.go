// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"errors"
	"log/slog"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The head of an answer: the session, then the audio section.
const (
	answerSession = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\na=setup:passive\r\na=group:BUNDLE 0\r\n"
	answerAudio   = "m=audio 4000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n"
)

func channel() MediaSection {
	return MediaSection{
		Media: "application", Port: 40000, Protocol: "UDP/DTLS/SCTP", Formats: []string{"webrtc-datachannel"},
		Attributes: []string{"setup:actpass", "sctp-port:5000"},
	}
}

func text() MediaSection {
	return MediaSection{Media: "text", Port: 40002, Protocol: "RTP/AVP", Formats: []string{"98", "99"}}
}

func TestAnOfferWithSectionsKeepsTheAudioPartAndAppendsThem(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	call, err := phone.Dial(t.Context(), room, WithMediaSections(channel()), WithMediaSections(), WithMediaSections(text()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = call.Hangup(t.Context()) }()
	body := p.await("INVITE", 1)[0].body
	want := audioOffer(offeredPort(t, body)) +
		"m=application 40000 UDP/DTLS/SCTP webrtc-datachannel\r\na=setup:actpass\r\na=sctp-port:5000\r\n" +
		"m=text 40002 RTP/AVP 98 99\r\n"
	if body != want {
		t.Errorf("offer %q, want %q", body, want)
	}
	// The far end answered with the audio only: every offered section is rejected.
	got := call.MediaSections()
	if len(got) != 2 || !got[0].Rejected || !got[1].Rejected || got[0].Media != "application" || got[1].Media != "text" || got[1].Protocol != "RTP/AVP" {
		t.Errorf("sections %+v, want both rejected, in the order offered", got)
	}
}

func TestADialWithoutSectionsHasNoneAndTakesAnyAnswerAsBefore(t *testing.T) {
	p := newSIPPeer(t)
	// An answer that a dial with sections would refuse.
	p.behave(behavior{inviteStatus: "200 OK", sections: "m=application x\r\nm=video 4 RTP/AVP 96\r\n"})
	phone, _ := testPhone(t, p)
	call, err := phone.Dial(t.Context(), room, WithMediaSections())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = call.Hangup(t.Context()) }()
	if got := call.MediaSections(); len(got) != 0 {
		t.Errorf("sections %+v, want none", got)
	}
}

func TestTheAnswerOfASectionIsReported(t *testing.T) {
	p := newSIPPeer(t)
	p.behave(behavior{inviteStatus: "200 OK", sections: "m=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\nc=IN IP4 192.0.2.7\r\na=setup:active\r\na=sctp-port:5000\r\n"})
	phone, _ := testPhone(t, p)
	sent := channel()
	option := WithMediaSections(sent)
	sent.Formats[0], sent.Attributes[0] = "changed", "changed" // the option has copies
	call, err := phone.Dial(t.Context(), room, option)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = call.Hangup(t.Context()) }()
	if body := p.await("INVITE", 1)[0].body; strings.Contains(body, "changed") {
		t.Errorf("the offer %q follows a change of the caller's slices", body)
	}
	want := []AnsweredSection{{
		Media: "application", Protocol: "UDP/DTLS/SCTP", Formats: []string{"webrtc-datachannel"},
		Address:    netip.MustParseAddrPort("192.0.2.7:9"),
		Attributes: []string{"setup:active", "sctp-port:5000"},
	}}
	got := call.MediaSections()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sections %+v, want %+v", got, want)
	}
	got[0].Formats[0], got[0].Attributes[0] = "changed", "changed"
	if again := call.MediaSections(); !reflect.DeepEqual(again, want) {
		t.Errorf("sections %+v after a change of the copy, want %+v", again, want)
	}
}

func TestTheSectionsOfAnAnswerAreRead(t *testing.T) {
	session := []string{"setup:passive", "group:BUNDLE 0"}
	app := func(address string, rejected bool, attributes ...string) AnsweredSection {
		s := AnsweredSection{Media: "application", Protocol: "UDP/DTLS/SCTP", Formats: []string{"webrtc-datachannel"}, Rejected: rejected, Attributes: attributes, SessionAttributes: session}
		if address != "" {
			s.Address = netip.MustParseAddrPort(address)
		}
		return s
	}
	missing := AnsweredSection{Media: "text", Protocol: "RTP/AVP", Rejected: true, SessionAttributes: session}
	const m = "m=application 5000 UDP/DTLS/SCTP webrtc-datachannel\r\n"
	for name, tc := range map[string]struct {
		lines string
		want  AnsweredSection
	}{
		"the address of the session":     {m + "a=mid:1\r\n", app("127.0.0.1:5000", false, "mid:1")},
		"an address of its own":          {m + "c=IN IP4 192.0.2.9\r\n", app("192.0.2.9:5000", false)},
		"the last of several of its own": {m + "c=IN IP4 192.0.2.8\r\nc=IN IP4 192.0.2.9\r\n", app("192.0.2.9:5000", false)},
		"the highest port":               {strings.Replace(m, "5000", "65535", 1), app("127.0.0.1:65535", false)},
		"rejected, no address checked":   {"m=application 0 UDP/DTLS/SCTP webrtc-datachannel\r\nc=IN IP4 0.0.0.0\r\na=x\r\n", app("", true, "x")},
		"missing":                        {"", AnsweredSection{Media: "application", Protocol: "UDP/DTLS/SCTP", Rejected: true, SessionAttributes: session}},
	} {
		got, err := answeredSections(answerSession+answerAudio+tc.lines, []MediaSection{channel(), text()})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if want := []AnsweredSection{tc.want, missing}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	// The sections do not share the session attributes.
	got, err := answeredSections(answerSession+answerAudio, []MediaSection{channel(), text()})
	if err != nil {
		t.Fatal(err)
	}
	got[0].SessionAttributes[0] = "changed"
	if !slices.Equal(got[1].SessionAttributes, session) {
		t.Errorf("session attributes %q of the second section, want %q", got[1].SessionAttributes, session)
	}
}

func TestABadAnswerToSectionsIsRefused(t *testing.T) {
	const m = "m=application 5000 UDP/DTLS/SCTP webrtc-datachannel\r\n"
	for name, sdp := range map[string]string{
		"audio is not the first section": answerSession + m + answerAudio,
		"more sections than offered":     answerSession + answerAudio + m + m,
		"another media":                  answerSession + answerAudio + "m=video 5000 UDP/DTLS/SCTP webrtc-datachannel\r\n",
		"another protocol":               answerSession + answerAudio + "m=application 5000 TCP/DTLS/SCTP webrtc-datachannel\r\n",
		"a rejected section of another":  answerSession + answerAudio + "m=video 0 RTP/AVP 96\r\n",
		"no format":                      answerSession + answerAudio + "m=application 5000 UDP/DTLS/SCTP\r\n",
		"a port that is no number":       answerSession + answerAudio + strings.Replace(m, "5000", "x", 1),
		"a port out of range":            answerSession + answerAudio + strings.Replace(m, "5000", "65536", 1),
		"a number of ports":              answerSession + answerAudio + strings.Replace(m, "5000", "5000/2", 1),
		"IPv6":                           answerSession + answerAudio + m + "c=IN IP6 ::1\r\n",
		"IPv6 as IP4":                    answerSession + answerAudio + m + "c=IN IP4 ::1\r\n",
		"any address":                    answerSession + answerAudio + m + "c=IN IP4 0.0.0.0\r\n",
		"a multicast address with a TTL": answerSession + answerAudio + m + "c=IN IP4 224.2.1.1/127\r\n",
		"a broken c= line":               answerSession + answerAudio + m + "c=IN IP4\r\n",
		"one unusable c= among several":  answerSession + answerAudio + m + "c=IN IP4 0.0.0.0\r\nc=IN IP4 192.0.2.9\r\n",
		"no c= at all":                   "v=0\r\n" + answerAudio + "c=IN IP4 127.0.0.1\r\n" + m,
		"an unusable c= of the session":  "c=IN IP6 ::1\r\n" + answerAudio + "c=IN IP4 127.0.0.1\r\n" + m,
	} {
		if got, err := answeredSections(sdp, []MediaSection{channel()}); err == nil {
			t.Errorf("%s: read as %+v", name, got)
		}
	}
}

func TestABadAnswerEndsTheCallBeforeItIsAnswered(t *testing.T) {
	for name, sections := range map[string]string{
		"a mismatch": "m=video 4 RTP/AVP 96\r\n",
		"surplus":    "m=application 0 UDP/DTLS/SCTP x\r\nm=text 0 RTP/AVP 98\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := newSIPPeer(t)
			p.behave(behavior{inviteStatus: "200 OK", sections: sections})
			phone, rec := testPhone(t, p)
			logs := &logBuffer{}
			phone.cfg.Log = slog.New(slog.NewJSONHandler(logs, nil))
			call, err := phone.Dial(t.Context(), room, WithMediaSections(channel()))
			var failed *DialError
			if !errors.As(err, &failed) || call != nil {
				t.Fatalf("dial: %v, want a DialError", err)
			}
			if lines := answerLines(t, logs); len(lines) != 1 {
				t.Errorf("%d lines about the media of the answer, want 1 although its sections are refused", len(lines))
			}
			p.await("ACK", 1)
			if len(p.received("BYE")) != 1 || rec.answered != 0 || len(rec.ends()) != 1 {
				t.Errorf("%d BYE, answered %d, %d ends; want 1, 0 and 1", len(p.received("BYE")), rec.answered, len(rec.ends()))
			}
		})
	}
}

func TestAnAnswerWithoutAudioFailsADialWithSections(t *testing.T) {
	p := newSIPPeer(t)
	// The audio has the address 0.0.0.0, which the phone cannot talk to: the call fails, with sections as without.
	p.behave(behavior{inviteStatus: "200 OK", sections: "c=IN IP4 0.0.0.0\r\n"})
	phone, _ := testPhone(t, p)
	_, err := phone.Dial(t.Context(), room, WithMediaSections(channel()))
	if err == nil || !strings.Contains(err.Error(), "no audio address") {
		t.Errorf("dial: %v, want the error of a missing audio", err)
	}
}

func TestSectionsThatCouldBreakTheOfferAreRefusedAndThePhoneStaysFree(t *testing.T) {
	p := newSIPPeer(t)
	phone, rec := testPhone(t, p)
	for name, change := range map[string]func(s *MediaSection){
		"no media":                  func(s *MediaSection) { s.Media = "" },
		"audio":                     func(s *MediaSection) { s.Media = "audio" },
		"Audio":                     func(s *MediaSection) { s.Media = "Audio" },
		"a space in the media":      func(s *MediaSection) { s.Media = "a b" },
		"a line break in the media": func(s *MediaSection) { s.Media = "application\r\na=x" },
		"a slash in the media":      func(s *MediaSection) { s.Media = "a/b" },
		"no protocol":               func(s *MediaSection) { s.Protocol = "" },
		"a space in the protocol":   func(s *MediaSection) { s.Protocol = "RTP AVP" },
		"a tab in the protocol":     func(s *MediaSection) { s.Protocol = "RTP\tAVP" },
		"no port":                   func(s *MediaSection) { s.Port = 0 },
		"no format":                 func(s *MediaSection) { s.Formats = nil },
		"an empty format":           func(s *MediaSection) { s.Formats = []string{""} },
		"a space in a format":       func(s *MediaSection) { s.Formats = []string{"0 8"} },
		"a DEL in a format":         func(s *MediaSection) { s.Formats = []string{"0\x7f"} },
		"an empty attribute":        func(s *MediaSection) { s.Attributes = []string{""} },
		"a tab in an attribute":     func(s *MediaSection) { s.Attributes = []string{"a\tb"} },
		"a line in an attribute":    func(s *MediaSection) { s.Attributes = []string{"ok", "x\r\nm=video 1 RTP/AVP 0"} },
		"a NUL in an attribute":     func(s *MediaSection) { s.Attributes = []string{"a\x00"} },
	} {
		s := channel()
		change(&s)
		call, err := phone.Dial(t.Context(), room, WithMediaSections(text(), s))
		var failed *DialError
		if err == nil || call != nil || errors.As(err, &failed) || errors.Is(err, ErrBusy) {
			t.Errorf("%s: %v, want it refused at once", name, err)
		}
	}
	if len(p.received("INVITE")) != 0 || len(rec.ends()) != 0 {
		t.Errorf("%d INVITE, %d ends; want nothing started", len(p.received("INVITE")), len(rec.ends()))
	}
	dial(t, phone)
}

func TestAnInviteWithADTLSSectionAndTheRouteOfTheLabFitsInOneUDPPacket(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	phone.cfg.Route = recorded
	s := channel()
	s.Attributes = []string{
		"setup:actpass", "sctp-port:5000", "max-message-size:262144",
		"fingerprint:sha-256 " + strings.TrimSuffix(strings.Repeat("AB:", 32), ":"),
	}
	call, err := phone.Dial(t.Context(), room, WithMediaSections(s))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = call.Hangup(t.Context()) }()
	invite := p.await("INVITE", 1)[0]
	t.Logf("INVITE of %d bytes", invite.size)
	if invite.size > maxUDPMessage || !strings.Contains(invite.body, "a=fingerprint:sha-256 ") {
		t.Errorf("INVITE of %d bytes", invite.size)
	}
}
