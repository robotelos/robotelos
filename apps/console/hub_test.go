// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"sync"
	"testing"
	"time"
)

type recorder struct {
	mu    sync.Mutex
	views map[string]ViewDTO
}

func (r *recorder) emit(name string, data any) {
	if v, ok := data.(ViewDTO); ok {
		r.mu.Lock()
		r.views[name] = v
		r.mu.Unlock()
	}
}

func (r *recorder) wait(t *testing.T, name string, ok func(ViewDTO) bool) ViewDTO {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		v, found := r.views[name]
		r.mu.Unlock()
		if found && ok(v) {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", name)
	return ViewDTO{}
}

func hasText(v ViewDTO, s string) bool {
	for _, m := range v.Messages {
		if strings.Contains(m.Text, s) {
			return true
		}
	}
	return false
}

// Two tabs of the same user on different transports see the same conversation,
// and a reconnect resumes without losing events.
func TestTwoClientsSameConversationAndReconnect(t *testing.T) {
	rec := &recorder{views: map[string]ViewDTO{}}
	h := NewHub(rec.emit)
	e, err := startEmbedded(10 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.close)
	h.embedded = e

	a, err := h.Connect(ConnectRequest{Name: "Alice laptop", Transport: "ws", URL: e.info.WebSocketURL, Token: "demo-alice"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Connect(ConnectRequest{Name: "Alice phone", Transport: "grpc", URL: e.info.GRPCAddr, Token: "demo-alice"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := h.CreateConversation(a.ID, "mock", "t")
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
	if va.Cursor != vb.Cursor || len(va.Participants) != 2 || len(va.Events) == 0 {
		t.Fatalf("views differ: %d/%d participants=%d", va.Cursor, vb.Cursor, len(va.Participants))
	}

	// The phone sends while the laptop reconnects; the laptop resumes and catches up.
	if err := h.Reconnect(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Send(b.ID, conv, "while you were away"); err != nil {
		t.Fatal(err)
	}
	rec.wait(t, "view:"+a.ID, func(v ViewDTO) bool { return hasText(v, "You said: while you were away") })

	// Bob is not a participant and sees nothing.
	bob, err := h.Connect(ConnectRequest{Name: "Bob", Transport: "ws", URL: e.info.WebSocketURL, Token: "demo-bob"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Subscribe(bob.ID, conv); err == nil || !strings.Contains(err.Error(), "unknown_conversation") {
		t.Fatalf("bob must not see the conversation: %v", err)
	}
}

// An approval raised in a conversation is shown on both devices, answered by a
// surface action on one of them, and the other sees the answered state.
func TestSurfaceActionAnswersApprovalOnTheOtherTransport(t *testing.T) {
	rec := &recorder{views: map[string]ViewDTO{}}
	h := NewHub(rec.emit)
	e, err := startEmbedded(10 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.close)

	a, _ := h.Connect(ConnectRequest{Name: "ws", Transport: "ws", URL: e.info.WebSocketURL, Token: "demo-alice"})
	b, _ := h.Connect(ConnectRequest{Name: "grpc", Transport: "grpc", URL: e.info.GRPCAddr, Token: "demo-alice"})
	conv, err := h.CreateConversation(a.ID, "mock", "t")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Subscribe(b.ID, conv); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Send(a.ID, conv, "run ls"); err != nil {
		t.Fatal(err)
	}
	open := func(v ViewDTO) bool {
		return len(v.Surfaces) == 1 && v.Surfaces[0].Revision == 1 && len(v.Obligations) == 1 && v.Obligations[0].Status == "open"
	}
	rec.wait(t, "view:"+a.ID, open)
	vb := rec.wait(t, "view:"+b.ID, open)

	// A forged action is refused before it reaches the server.
	if _, err := h.SurfaceAction(b.ID, conv, "robotelos.delete_everything", nil); err == nil {
		t.Fatal("an unknown surface action must be refused")
	}
	r, err := h.SurfaceAction(b.ID, conv, "robotelos.answer_obligation", map[string]any{"obligation_id": vb.Obligations[0].ID, "choice": "approve"})
	if err != nil || r.Disposition != "ACCEPTED" {
		t.Fatalf("action: %+v %v", r, err)
	}
	done := func(v ViewDTO) bool {
		return hasText(v, "Done. Ran: ls") && len(v.Obligations) == 1 && v.Obligations[0].Status == "answered" && v.Surfaces[0].Revision == 2
	}
	va := rec.wait(t, "view:"+a.ID, done)
	vb = rec.wait(t, "view:"+b.ID, done)
	if va.Cursor != vb.Cursor {
		t.Fatalf("cursors differ: %d vs %d", va.Cursor, vb.Cursor)
	}
	// The same click again, on the other device, is stale.
	r, err = h.SurfaceAction(a.ID, conv, "robotelos.answer_obligation", map[string]any{"obligation_id": va.Obligations[0].ID, "choice": "reject"})
	if err == nil && r.Disposition != "STALE" && r.Disposition != "REJECTED" {
		t.Fatalf("second answer: %+v", r)
	}
}

// A widget's button is pressed through the same bridge: the UI adds the widget and its revision to the action id, nothing else is sent,
// and the server decides. A press without them is refused before it is sent.
func TestSurfaceActionPressesAWidgetsButton(t *testing.T) {
	rec := &recorder{views: map[string]ViewDTO{}}
	h := NewHub(rec.emit)
	e, err := startEmbedded(10 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.close)
	a, _ := h.Connect(ConnectRequest{Name: "ws", Transport: "ws", URL: e.info.WebSocketURL, Token: "demo-alice"})
	conv, err := h.CreateConversation(a.ID, "mock", "t")
	if err != nil {
		t.Fatal(err)
	}
	for _, ctx := range []map[string]any{
		{"action_id": "pause-r0"},
		{"surface_id": "srf_list:things.list", "action_id": "pause-r0"},
		{"surface_id": "srf_list:things.list", "revision": 1.5, "action_id": "pause-r0"},
		{"surface_id": "srf_list:things.list", "revision": 1.0},
	} {
		if _, err := h.SurfaceAction(a.ID, conv, "robotelos.surface_action", ctx); err == nil {
			t.Errorf("a press of %v was sent", ctx)
		}
	}
	r, err := h.SurfaceAction(a.ID, conv, "robotelos.surface_action", map[string]any{"surface_id": "srf_list:things.list", "revision": 1.0, "action_id": "pause-r0"})
	if err != nil || r.Disposition != "REJECTED" || r.Error == nil || r.Error.Code != "unknown_target" {
		t.Fatalf("a press of a widget the conversation does not have: %+v %v, want the server's refusal", r, err)
	}
}
