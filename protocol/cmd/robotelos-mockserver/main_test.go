// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func start(t *testing.T, env map[string]string, args ...string) (addr string, stop func() int) {
	t.Helper()
	for k, v := range env {
		t.Setenv(k, v)
	}
	out, errb := &syncBuffer{}, &syncBuffer{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() { done <- run(ctx, args, out, errb) }()
	re := regexp.MustCompile(`listening on (\S+)`)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if m := re.FindStringSubmatch(out.String()); m != nil {
			return m[1], func() int { cancel(); return <-done }
		}
		select {
		case code := <-done:
			t.Fatalf("exited with %d before listening: %s", code, errb.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	cancel()
	t.Fatalf("it did not listen: %s", errb.String())
	return "", nil
}

func TestTheMockServerAnswersAConversationOverWebSocketWithItsToken(t *testing.T) {
	addr, stop := start(t, map[string]string{"ROBOTELOS_MOCK_TOKEN": "mock-token"}, "--listen", "127.0.0.1:0")
	ctx := t.Context()
	c, err := robotelos.Connect(ctx, robotelos.Options{Transport: dial.WebSocket, URL: "ws://" + addr + "/v1/ws", Token: "mock-token", ClientName: "t"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := c.Start(ctx, "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := conv.Ask(ctx, "hello there")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply.Text, "You said: hello there") {
		t.Errorf("reply = %q", reply.Text)
	}
	_ = c.Close()
	if code := stop(); code != 0 {
		t.Errorf("exit %d", code)
	}
}

func TestAWrongTokenIsRefused(t *testing.T) {
	addr, stop := start(t, map[string]string{"ROBOTELOS_MOCK_TOKEN": "mock-token"}, "--listen", "127.0.0.1:0")
	defer stop()
	_, err := robotelos.Connect(t.Context(), robotelos.Options{Transport: dial.WebSocket, URL: "ws://" + addr + "/v1/ws", Token: "wrong", ClientName: "t", Reconnect: robotelos.Reconnect{Disabled: true}})
	if err == nil {
		t.Error("a connection with the wrong token was accepted")
	}
}

func TestItNeedsATokenAndRefusesUnknownFlags(t *testing.T) {
	t.Setenv("ROBOTELOS_MOCK_TOKEN", "")
	var out, errb bytes.Buffer
	if code := run(t.Context(), []string{"--listen", "127.0.0.1:0"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "ROBOTELOS_MOCK_TOKEN") {
		t.Errorf("no token: exit %d: %s", code, errb.String())
	}
	t.Setenv("ROBOTELOS_MOCK_TOKEN", "x")
	if code := run(t.Context(), []string{"--nonsense"}, &out, &errb); code != 2 {
		t.Errorf("unknown flag: exit %d", code)
	}
}

func TestADelayMakesTheReplyLate(t *testing.T) {
	addr, stop := start(t, map[string]string{"ROBOTELOS_MOCK_TOKEN": "mock-token"}, "--listen", "127.0.0.1:0", "--delay", "300ms")
	defer stop()
	c, err := robotelos.Connect(t.Context(), robotelos.Options{Transport: dial.WebSocket, URL: "ws://" + addr + "/v1/ws", Token: "mock-token", ClientName: "t"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	conv, err := c.Start(t.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if _, err := conv.Ask(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took < 300*time.Millisecond {
		t.Errorf("the reply came after %v", took)
	}
}

func TestANegativeDelayIsRefused(t *testing.T) {
	t.Setenv("ROBOTELOS_MOCK_TOKEN", "x")
	var out, errb bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if code := run(ctx, []string{"--listen", "127.0.0.1:0", "--delay", "-1s"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "--delay") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}

func TestHelpExitsZeroAndPositionalsAreUsageMistakes(t *testing.T) {
	t.Setenv("ROBOTELOS_MOCK_TOKEN", "x")
	var out, errb bytes.Buffer
	if code := run(t.Context(), []string{"-h"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "--listen") || !strings.Contains(out.String(), "127.0.0.1:8788") {
		t.Errorf("-h: exit %d: %s", code, out.String())
	}
	errb.Reset()
	if code := run(t.Context(), []string{"--listen", "127.0.0.1:0", "extra"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), `unexpected argument "extra"`) {
		t.Errorf("positional: exit %d: %s", code, errb.String())
	}
}

func TestAListenErrorIsAFailure(t *testing.T) {
	t.Setenv("ROBOTELOS_MOCK_TOKEN", "x")
	var out, errb bytes.Buffer
	if code := run(t.Context(), []string{"--listen", "not-an-address"}, &out, &errb); code != 1 || !strings.HasPrefix(errb.String(), "robotelos-mockserver: listen:") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}
