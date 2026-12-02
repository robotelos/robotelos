// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAddressesAreRewrittenForTheGatewayContainer(t *testing.T) {
	t.Setenv("CONSOLE_VOICE_HOST", "host.docker.internal")
	cases := map[string]string{
		"ws://127.0.0.1:5001/v1/ws":     "ws://host.docker.internal:5001/v1/ws",
		"http://localhost:8080":         "http://host.docker.internal:8080",
		"127.0.0.1:5002":                "host.docker.internal:5002",
		"ws://[::]:5003/v1/ws":          "ws://host.docker.internal:5003/v1/ws", // a server bound to all addresses
		"http://[::]:5004":              "http://host.docker.internal:5004",
		"[::]:5005":                     "host.docker.internal:5005",
		"0.0.0.0:5006":                  "host.docker.internal:5006",
		"ws://robotelos.example.com/v1": "ws://robotelos.example.com/v1",
		"robotelos.example.com:443":     "robotelos.example.com:443",
	}
	for in, want := range cases {
		if got := asSeenByTheGateway(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

// The console passes the person's token and the address of its own server, and gets a room
// and a token to join; it never needs the LiveKit secret.
func TestVoiceStartAsksTheGatewayAsThePersonOfTheClient(t *testing.T) {
	var got map[string]string
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/sessions" {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &got)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"abc","room":"robotelos-abc","livekit_url":"wss://lk.example","user_token":"jwt"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(gw.Close)
	t.Setenv("CONSOLE_VOICE_GATEWAY", gw.URL)

	h := NewHub(nil)
	h.sessions["s1"] = &session{info: SessionInfo{ID: "s1", Name: "Alice · ws"}, req: ConnectRequest{Token: "demo-alice", Transport: "ws", URL: "ws://127.0.0.1:5001/v1/ws"}}
	info, err := h.VoiceStart("s1", "conv_1", "de")
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != "abc" || info.Room != "robotelos-abc" || info.LiveKitURL != "wss://lk.example" || info.UserToken != "jwt" {
		t.Fatalf("%+v", info)
	}
	if got["conversation_id"] != "conv_1" || got["robotelos_token"] != "demo-alice" || got["robotelos_transport"] != "ws" ||
		!strings.Contains(got["robotelos_url"], "host.docker.internal:5001") || got["language"] != "de" {
		t.Fatalf("the gateway was asked %+v", got)
	}
	if err := h.VoiceStop("abc"); err != nil {
		t.Fatal(err)
	}
}

func TestVoiceStartExplainsAnUnreachableGateway(t *testing.T) {
	t.Setenv("CONSOLE_VOICE_GATEWAY", "http://127.0.0.1:1")
	h := NewHub(nil)
	h.sessions["s1"] = &session{info: SessionInfo{ID: "s1"}, req: ConnectRequest{Token: "t", Transport: "ws", URL: "ws://127.0.0.1:1"}}
	if _, err := h.VoiceStart("s1", "c", ""); err == nil || !strings.Contains(err.Error(), "not reachable") {
		t.Fatalf("%v", err)
	}
	if _, err := h.VoiceStart("nope", "c", ""); err == nil {
		t.Fatal("an unknown client session started a call")
	}
}
