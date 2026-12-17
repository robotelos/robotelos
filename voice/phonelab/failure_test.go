// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAMessageThatIsNotSIPIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"no end of the headers": "BYE sip:a@b SIP/2.0\r\nCSeq: 1 BYE\r\n",
		"one word":              "BYE\r\n\r\n",
		"a status of letters":   "SIP/2.0 OK fine\r\n\r\n",
		"another protocol":      "GET / HTTP/1.1\r\n\r\n",
		"a header with no name": "SIP/2.0 200 OK\r\nCSeq\r\n\r\n",
	} {
		if m, ok := parseMessage([]byte(text)); ok {
			t.Errorf("%s was read as %+v", name, m)
		}
	}
}

func TestShortHeaderNamesAndRoutesAreRead(t *testing.T) {
	m, ok := parseMessage([]byte("SIP/2.0 200 OK\r\ni: call-1\r\nm: sip:room@x:5094;expires=60\r\n" +
		"Record-Route: <sip:a;lr;x=\"1,2\">, <sip:b;lr>\r\nRecord-Route: <sip:c;lr>\r\n\r\n"))
	if !ok || m.get("Call-ID") != "call-1" || m.get("CSeq") != "" {
		t.Fatalf("%+v %v", m, ok)
	}
	if got := m.contactURI(); got != "sip:room@x:5094" {
		t.Errorf("contact %q: a parameter after a URI without brackets belongs to the header", got)
	}
	if got, want := m.recordRoute(), []string{`<sip:a;lr;x="1,2">`, "<sip:b;lr>", "<sip:c;lr>"}; !slices.Equal(got, want) {
		t.Errorf("routes %q, want %q", got, want)
	}
}

func TestAnAnswerWithoutAnAudioAddressIsRefused(t *testing.T) {
	for name, sdp := range map[string]string{
		"no address":    "m=audio 4000 RTP/AVP 0\r\n",
		"no audio":      "c=IN IP4 127.0.0.1\r\n",
		"a closed line": "c=IN IP4 127.0.0.1\r\nm=audio 0 RTP/AVP 0\r\n",
		"another codec": "c=IN IP4 127.0.0.1\r\nm=audio 4000 RTP/AVP 8\r\n",
		"any address":   "c=IN IP4 0.0.0.0\r\nm=audio 4000 RTP/AVP 0\r\n",
	} {
		if peer, _, err := sdpPeer(sdp); err == nil {
			t.Errorf("%s: audio goes to %v", name, peer)
		}
	}
}

func TestAHangUpThatIsNotAnsweredIsReported(t *testing.T) {
	for _, gone := range []bool{false, true} {
		p := newSIPPeer(t)
		phone, _ := testPhone(t, p)
		if err := phone.Dial(t.Context()); err != nil {
			t.Fatal(err)
		}
		p.behave(behavior{byeLost: 1000})
		ctx, cancel := context.WithCancel(t.Context())
		if gone {
			cancel()
		}
		err := phone.Hangup(ctx)
		cancel()
		if err == nil || errors.Is(err, context.Canceled) != gone {
			t.Errorf("request gone %v: %v", gone, err)
		}
		if n := len(p.await("BYE", 1)); !gone && n < 2 {
			t.Errorf("%d BYE, want repeats", n)
		}
		if again := phone.Hangup(t.Context()); !errors.Is(again, err) {
			t.Errorf("the second hang-up says %v, the first said %v", again, err)
		}
	}
}

func TestAPhoneWhoseAddressIsTakenSaysSo(t *testing.T) {
	taken := loopback(t)
	phone, _ := testPhone(t, newSIPPeer(t))
	phone.cfg.Line.Address = taken.LocalAddr().(*net.UDPAddr).AddrPort()
	if err := phone.Dial(t.Context()); err == nil || !strings.Contains(err.Error(), "bind the SIP address") {
		t.Fatalf("dial: %v", err)
	}
	if err := phone.Hangup(t.Context()); err != nil {
		t.Errorf("hang-up of a phone that never dialed: %v", err)
	}
}

func TestAPersonHearsTheAssistantOnlyDuringTheCall(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	me := lab.NewPerson()
	outside := func(when string) {
		t.Helper()
		_, _, waitErr := me.AwaitAgentSpeaking(t.Context(), time.Millisecond)
		_, _, listenErr := me.ListenForAgent(t.Context(), time.Time{}, time.Millisecond)
		for what, err := range map[string]error{"speak": me.Speak(t.Context(), tone(480, 9000)), "wait": waitErr, "listen": listenErr} {
			if !errors.Is(err, errNotInCall) {
				t.Errorf("%s the call, %s: %v", when, what, err)
			}
		}
		if all := me.AgentStretches(); all != nil {
			t.Errorf("%s the call: heard %v", when, all)
		}
	}
	outside("before")
	if err := me.Join(t.Context(), "", "no such call"); err == nil {
		t.Error("joined a call that does not exist")
	}

	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	if err := me.Join(t.Context(), "", s.ID); err != nil {
		t.Fatal(err)
	}
	asked := time.Now()
	if _, ok, err := me.ListenForAgent(t.Context(), asked, 20*time.Millisecond); ok || err != nil {
		t.Errorf("heard an assistant that said nothing: %v", err)
	}
	w.soundEverywhere(tone(160, 9000))
	if since, ok, err := me.AwaitAgentSpeaking(t.Context(), time.Second); !ok || err != nil || since.Before(asked) {
		t.Errorf("the assistant speaks since %v, %v, %v", since, ok, err)
	}
	if speech, ok, err := me.ListenForAgent(t.Context(), asked, 5*time.Second); !ok || err != nil || speech.Start.Before(asked) {
		t.Errorf("heard %+v, %v, %v", speech, ok, err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := me.AwaitAgentSpeaking(gone, time.Minute); !errors.Is(err, context.Canceled) {
		t.Errorf("wait of a request that is gone: %v", err)
	}
	if _, _, err := me.ListenForAgent(gone, time.Now(), time.Minute); !errors.Is(err, context.Canceled) {
		t.Errorf("listening of a request that is gone: %v", err)
	}
	if err := me.Leave(); err != nil {
		t.Fatal(err)
	}
	outside("after")
	lab.Close(t.Context())
}

// TestADismissalThatFailsSaysSoAndTheCallStillEnds: the closing lines would claim that the assistant is gone.
func TestADismissalThatFailsSaysSoAndTheCallStillEnds(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	lab.removeLimit = 300 * time.Millisecond
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	w.fail = "remove assistant"
	w.mu.Unlock()
	if err := lab.Dismiss(t.Context(), s.ID); err == nil || !strings.Contains(err.Error(), "take the assistant out") {
		t.Errorf("dismiss: %v", err)
	}
	steps := w.steps()
	inOrder(t, steps, "assistant stops", "remove assistant")
	if count(steps, "other says 2004") != 0 {
		t.Error("the closing lines were said although the assistant may still be there")
	}
	if err := lab.Stop(t.Context(), s.ID); err == nil {
		t.Error("the end of the call hides that the assistant may still be there")
	}
	inOrder(t, w.steps(), "hang up user", "close room")
	checkReport(t, lab, s.ID, "broken: remove assistant")
	if _, err := lab.Timings(t.Context(), s.ID); err == nil {
		t.Error("timings of a call that is over")
	}
}

func TestADismissalWhoseRequestIsGoneTakesTheAssistantOutAtOnce(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := lab.Dismiss(gone, s.ID); !errors.Is(err, context.Canceled) {
		t.Errorf("dismiss: %v", err)
	}
	steps := w.steps()
	inOrder(t, steps, "assistant stops", "remove assistant")
	if count(steps, "other says 2004") != 0 {
		t.Error("the closing lines were said")
	}
	lab.Close(t.Context())
}

func TestARoomReportsWhatAsteriskRefuses(t *testing.T) {
	for _, tc := range []struct{ refused, want string }{
		{"/ari/events", "listen for callers"},
		{"/ari/bridges", "answered 503"},
		{"/addChannel", "put the person into the room"},
		{"/channels/externalMedia", "create a leg"},
		{"/variable", "audio address of a leg"},
		{"DELETE /ari/bridges", "close the room"},
	} {
		t.Run(tc.refused, func(t *testing.T) {
			ari := &ariServer{events: make(chan string, 8)}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				refused := strings.Contains(r.Method+" "+r.URL.Path, tc.refused)
				if tc.refused == "/ari/bridges" {
					refused = r.Method == http.MethodPost && r.URL.Path == tc.refused
				}
				if refused {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				ari.ServeHTTP(w, r)
			}))
			defer srv.Close()
			room, err := NewRoom(RoomConfig{Endpoint: srv.URL + "/ari", User: "lab", Password: "secret", App: "robotelos-lab", RTPHost: netip.MustParseAddr("127.0.0.1")})
			if err != nil {
				t.Fatal(err)
			}
			use := func() error {
				if _, err := room.Open(t.Context()); err != nil {
					return err
				}
				ari.events <- `{"type":"StasisStart","channel":{"id":"person.1","name":"PJSIP/core-00000001"}}`
				if err := room.Admit(t.Context()); err != nil {
					return err
				}
				if err := room.Create(t.Context(), "leg-1"); err != nil {
					return err
				}
				_, err := room.Transport(t.Context(), "leg-1")
				return err
			}
			err = errors.Join(use(), room.Close(t.Context()))
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") {
				t.Errorf("%v, want it to say %q and no password", err, tc.want)
			}
		})
	}
}

// TestARoomWhoseEventsEndedAdmitsNobody: Asterisk went away while a person was expected.
func TestARoomWhoseEventsEndedAdmitsNobody(t *testing.T) {
	srv := httptest.NewServer(&ariServer{events: make(chan string)})
	defer srv.Close()
	room, err := NewRoom(RoomConfig{Endpoint: srv.URL + "/ari", User: "lab", Password: "secret", App: "robotelos-lab", RTPHost: netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	if err := room.Close(t.Context()); err != nil {
		t.Errorf("closing a room that was never opened: %v", err)
	}
	if _, err := room.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := room.(*ariRoom).events.CloseNow(); err != nil {
		t.Fatal(err)
	}
	waiting, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := room.Admit(waiting); err == nil || !strings.Contains(err.Error(), "have ended") {
		t.Errorf("admit: %v", err)
	}
	_ = room.Close(t.Context())
}
