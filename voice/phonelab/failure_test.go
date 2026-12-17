// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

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
