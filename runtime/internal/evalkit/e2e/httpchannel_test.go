// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// fakeCaller is a voice caller service (voice/cmd/voice-caller) as the runner sees it.
type fakeCaller struct {
	mu      sync.Mutex
	started []map[string]any
	said    []map[string]any
	hungup  []string
	auth    []string
	failSay bool
}

func (f *fakeCaller) handler() http.Handler {
	mux := http.NewServeMux()
	record := func(r *http.Request) {
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
	}
	mux.HandleFunc("POST /v1/calls", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.started = append(f.started, b)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "call-1"})
	})
	mux.HandleFunc("POST /v1/calls/{id}/say", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		if f.failSay {
			http.Error(w, `{"error":"the person could not speak"}`, http.StatusBadGateway)
			return
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.said = append(f.said, b)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]float64{"speech_ms": 1500, "first_audio_ms": 700})
	})
	mux.HandleFunc("DELETE /v1/calls/{id}", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		f.mu.Lock()
		f.hungup = append(f.hungup, r.PathValue("id"))
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func TestTheHTTPChannelStartsACallSpeaksIntoItAndHangsUp(t *testing.T) {
	fc := &fakeCaller{}
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	ch := &e2e.HTTPChannel{BaseURL: srv.URL + "/", Token: "caller-secret", RobotelosToken: "robotelos-tok", RobotelosURL: "ws://host.docker.internal:8788/v1/ws", RobotelosTransport: "ws", Language: "de", ListenFor: 8 * time.Second}

	side, err := ch.Open(t.Context(), "conv_1", e2e.Cast{})
	if err != nil {
		t.Fatal(err)
	}
	said, err := side.Say(t.Context(), evals.Utterance{Say: "Hallo, ich möchte einen Tisch"})
	if err != nil {
		t.Fatal(err)
	}
	if err := side.Close(); err != nil {
		t.Fatal(err)
	}

	if len(fc.started) != 1 || fc.started[0]["conversation_id"] != "conv_1" || fc.started[0]["robotelos_token"] != "robotelos-tok" ||
		fc.started[0]["robotelos_url"] != "ws://host.docker.internal:8788/v1/ws" || fc.started[0]["language"] != "de" {
		t.Errorf("start = %v", fc.started)
	}
	if len(fc.said) != 1 || fc.said[0]["text"] != "Hallo, ich möchte einen Tisch" || fc.said[0]["listen_ms"] != float64(8000) {
		t.Errorf("say = %v", fc.said)
	}
	if said.Metrics["speech_ms"] != 1500 || said.Metrics["first_audio_ms"] != 700 {
		t.Errorf("metrics = %v", said.Metrics)
	}
	if len(fc.hungup) != 1 || fc.hungup[0] != "call-1" {
		t.Errorf("hung up %v", fc.hungup)
	}
	for _, a := range fc.auth {
		if a != "Bearer caller-secret" {
			t.Errorf("a request carried %q", a)
		}
	}
}

func TestTheHTTPChannelReportsWhatTheCallerSaysWentWrong(t *testing.T) {
	fc := &fakeCaller{failSay: true}
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	ch := &e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t"}
	side, err := ch.Open(t.Context(), "c", e2e.Cast{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = side.Close() }()
	if _, err := side.Say(t.Context(), evals.Utterance{Say: "hi"}); err == nil || !strings.Contains(err.Error(), "could not speak") {
		t.Errorf("err = %v, want the caller's message", err)
	}
}

func TestTheHTTPChannelRefusesAnUnreachableOrRefusingCaller(t *testing.T) {
	if _, err := (&e2e.HTTPChannel{BaseURL: "http://127.0.0.1:1", RobotelosToken: "t"}).Open(t.Context(), "c", e2e.Cast{}); err == nil {
		t.Error("an unreachable caller was accepted")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusUnauthorized) }))
	t.Cleanup(srv.Close)
	if _, err := (&e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t"}).Open(t.Context(), "c", e2e.Cast{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("err = %v, want the status", err)
	}
}

// A caller's answer can carry a token (the error of a room's client does). The runner puts errors
// into reports, so it removes anything that looks like one, whatever the caller did.
func TestNoTokenOfTheCallersAnswerReachesAnError(t *testing.T) {
	const tok = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJwZXJzb24ifQ.c2lnbmF0dXJl"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"join failed: invalid token `+tok+` end"}`, http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	_, err := (&e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t"}).Open(t.Context(), "c", e2e.Cast{})
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "eyJ") || strings.Contains(err.Error(), "c2lnbmF0dXJl") {
		t.Errorf("the error carries a token: %v", err)
	}
	if !strings.Contains(err.Error(), "join failed") || !strings.Contains(err.Error(), "end") {
		t.Errorf("the rest of the message was lost: %v", err)
	}
}

func TestHangUpAndRejoinEndAndStartCallsAndTheSideCannotSpeakInBetween(t *testing.T) {
	fc := &fakeCaller{}
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	side, err := (&e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t"}).Open(t.Context(), "conv_1", e2e.Cast{})
	if err != nil {
		t.Fatal(err)
	}
	hang, ok := side.(e2e.Hangupper)
	rejoin, ok2 := side.(e2e.Rejoiner)
	if !ok || !ok2 {
		t.Fatal("the HTTP channel's side cannot hang up or call again")
	}
	if err := hang.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := side.Say(t.Context(), evals.Utterance{Say: "hello?"}); err == nil {
		t.Error("the person spoke while not on a call")
	}
	if err := rejoin.Rejoin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := rejoin.Rejoin(t.Context()); err == nil {
		t.Error("a person who is on a call called again")
	}
	if _, err := side.Say(t.Context(), evals.Utterance{Say: "back"}); err != nil {
		t.Fatal(err)
	}
	if err := side.Close(); err != nil {
		t.Fatal(err)
	}
	if err := side.Close(); err != nil {
		t.Errorf("a second close: %v", err)
	}
	if len(fc.started) != 2 || len(fc.hungup) != 2 {
		t.Errorf("calls started %d, hung up %d, want 2 and 2", len(fc.started), len(fc.hungup))
	}
}

func TestThePersonasVoiceAndLanguageReachTheCaller(t *testing.T) {
	fc := &fakeCaller{}
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	side, err := (&e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t", Language: "de"}).Open(t.Context(), "c", e2e.Cast{Voice: "voice-7", Language: "tr"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = side.Close() }()
	if _, err := side.Say(t.Context(), evals.Utterance{Say: "merhaba"}); err != nil {
		t.Fatal(err)
	}
	if _, err := side.Say(t.Context(), evals.Utterance{Say: "hallo", Language: "de"}); err != nil {
		t.Fatal(err)
	}
	if fc.started[0]["voice"] != "voice-7" || fc.started[0]["language"] != "tr" {
		t.Errorf("start = %v", fc.started[0])
	}
	if fc.said[0]["language"] != "tr" || fc.said[1]["language"] != "de" {
		t.Errorf("languages of the utterances: %v and %v, want the persona's and then the utterance's own", fc.said[0]["language"], fc.said[1]["language"])
	}
}
