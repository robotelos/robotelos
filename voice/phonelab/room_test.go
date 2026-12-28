// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// ariServer is as much of Asterisk's REST interface as the room uses.
type ariServer struct {
	mu     sync.Mutex
	asked  []string
	events chan string
}

func (s *ariServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, password, _ := r.BasicAuth()
	if user != "lab" || password != "secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/ari/events" {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		ctx := ws.CloseRead(r.Context())
		for {
			select {
			case e := <-s.events:
				_ = ws.Write(ctx, websocket.MessageText, []byte(e))
			case <-ctx.Done():
				return
			}
		}
	}
	s.mu.Lock()
	s.asked = append(s.asked, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+r.URL.Query().Get("channel")))
	s.mu.Unlock()
	switch r.URL.Query().Get("variable") {
	case "UNICASTRTP_LOCAL_ADDRESS":
		_, _ = fmt.Fprint(w, `{"value":"127.0.0.1"}`)
	case "UNICASTRTP_LOCAL_PORT":
		_, _ = fmt.Fprint(w, `{"value":"40000"}`)
	default:
		_, _ = fmt.Fprint(w, `{}`)
	}
}

func (s *ariServer) saw(what string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.asked {
		if strings.Contains(a, what) {
			return true
		}
	}
	return false
}

func TestTheRoomPutsPeopleOnOneBridgeAndLeavesNothingBehind(t *testing.T) {
	ari := &ariServer{events: make(chan string, 8)}
	srv := httptest.NewServer(ari)
	defer srv.Close()
	room, err := NewRoom(RoomConfig{Endpoint: srv.URL + "/ari", User: "lab", Password: "secret", App: "robotelos-lab", RTPHost: netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	// The room outlives the request that opened it.
	opening, opened := context.WithCancel(t.Context())
	bridge, err := room.Open(opening)
	opened()
	if err != nil || !ari.saw("POST /ari/bridges") {
		t.Fatalf("open: %v", err)
	}
	ari.events <- `{"type":"StasisStart","channel":{"id":"media.1","name":"UnicastRTP/127.0.0.1:4000-0x1"}}`
	ari.events <- `{"type":"StasisStart","channel":{"id":"person.1","name":"PJSIP/core-00000001"}}`
	if err := room.Admit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !ari.saw("POST /ari/bridges/"+bridge+"/addChannel person.1") || ari.saw("media.1") {
		t.Errorf("asked %v", ari.asked)
	}
	short, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if err := room.Admit(short); err == nil {
		t.Error("admitted a person who never came")
	}
	if err := room.Create(t.Context(), "leg-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := room.Transport(t.Context(), "leg-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := room.Transport(t.Context(), "leg-2"); err == nil {
		t.Error("a transport for a leg that was not created")
	}
	if err := room.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DELETE /ari/channels/person.1", "DELETE /ari/channels/leg-1", "DELETE /ari/bridges/" + bridge} {
		if !ari.saw(want) {
			t.Errorf("no %s in %v", want, ari.asked)
		}
	}
}

func TestARoomRefusesPlainHTTPToAnotherMachine(t *testing.T) {
	if _, err := NewRoom(RoomConfig{Endpoint: "http://192.0.2.1:8088/ari", User: "u", Password: "p", App: "a", RTPHost: netip.MustParseAddr("127.0.0.1")}); err == nil {
		t.Error("the password would cross the network in plain text")
	}
}

// TestARoomWhoseBridgeIsGoneClosesWithoutError: the bridge may vanish before the room is closed.
func TestARoomWhoseBridgeIsGoneClosesWithoutError(t *testing.T) {
	ari := &ariServer{events: make(chan string)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/ari/bridges/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ari.ServeHTTP(w, r)
	}))
	defer srv.Close()
	room, err := NewRoom(RoomConfig{Endpoint: srv.URL + "/ari", User: "lab", Password: "secret", App: "robotelos-lab", RTPHost: netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := room.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := room.Close(t.Context()); err != nil {
		t.Errorf("close: %v", err)
	}
}
