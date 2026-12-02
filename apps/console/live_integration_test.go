//go:build live

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"strings"
	"testing"
)

// The console against the real gateway of `robotelos dev up` (start it first):
//
//	go test -tags live -run TestLive ./apps/console
//
// Alice on two transports sees one conversation with the agent's reply, and Bob, who has an account
// of his own, does not see it.
func TestLiveStackAliceOnTwoTransportsAndBobSeesNothing(t *testing.T) {
	home, _ := os.UserHomeDir()
	info := liveServer(os.Getenv, home)
	if info.Error != "" {
		t.Skip(info.Error)
	}
	token := func(name string) string {
		for _, u := range info.Users {
			if u.Name == name {
				return u.Token
			}
		}
		t.Fatalf("no user %s in %+v", name, info.Users)
		return ""
	}
	rec := &recorder{views: map[string]ViewDTO{}}
	h := NewHub(rec.emit)
	a, err := h.Connect(ConnectRequest{Name: "Alice ws", Transport: "ws", URL: info.WebSocketURL, Token: token("Alice")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Connect(ConnectRequest{Name: "Alice grpc", Transport: "grpc", URL: info.GRPCAddr, Token: token("Alice")})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := h.CreateConversation(a.ID, "mock", "live")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Subscribe(b.ID, conv); err != nil {
		t.Fatal(err)
	}
	if r, err := h.Send(a.ID, conv, "hello"); err != nil || r.Disposition != "ACCEPTED" {
		t.Fatalf("send: %+v %v", r, err)
	}
	va := rec.wait(t, "view:"+a.ID, func(v ViewDTO) bool { return hasText(v, "You said: hello") })
	vb := rec.wait(t, "view:"+b.ID, func(v ViewDTO) bool { return hasText(v, "You said: hello") })
	if va.Cursor != vb.Cursor {
		t.Fatalf("the two transports differ: %d and %d", va.Cursor, vb.Cursor)
	}
	bob, err := h.Connect(ConnectRequest{Name: "Bob", Transport: "ws", URL: info.WebSocketURL, Token: token("Bob")})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Subscribe(bob.ID, conv); err == nil || !strings.Contains(err.Error(), "unknown_conversation") {
		t.Fatalf("Bob must not see Alice's conversation: %v", err)
	}
}
