// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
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

// runChat runs the command with the token in ROBOTELOS_TOKEN (none when token is empty) and an empty home.
func runChat(t *testing.T, token string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	out, errb := &syncBuffer{}, &syncBuffer{}
	code = run(t.Context(), args, env{stdin: strings.NewReader(""), stdout: out, stderr: errb, getenv: tokenEnv(token), home: t.TempDir()})
	return code, out.String(), errb.String()
}

func TestHelpExitsZeroAndOffersNoTokenFlag(t *testing.T) {
	code, out, _ := runChat(t, "", "-h")
	if code != 0 || !strings.Contains(out, "--transport") || !strings.Contains(out, "ROBOTELOS_TOKEN") || strings.Contains(out, "--token") {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestVersionPrintsTheBuildStampWithoutAToken(t *testing.T) {
	code, out, errb := runChat(t, "", "--version")
	want := version.Get().String("robotelos-chat") + "\n"
	if code != 0 || out != want || errb != "" {
		t.Errorf("exit %d, stdout %q (want %q), stderr %q", code, out, want, errb)
	}
}

func TestUsageMistakesExitTwo(t *testing.T) {
	for _, c := range []struct {
		name, token string
		args        []string
		want        string
	}{
		{"the token flag is gone", "x", []string{"--token", "secret"}, "unknown flag: --token"},
		{"unknown transport", "x", []string{"--transport", "bogus"}, `unknown transport "bogus"`},
		{"positional argument", "x", []string{"hello"}, `unexpected argument "hello"`},
		{"single-dash long flag", "x", []string{"-transport", "ws"}, "unknown shorthand flag"},
		{"no token", "", nil, "ROBOTELOS_TOKEN"},
	} {
		code, _, errb := runChat(t, c.token, c.args...)
		if code != 2 || !strings.Contains(errb, c.want) || !strings.Contains(errb, "robotelos-chat --help") {
			t.Errorf("%s: exit %d: %s", c.name, code, errb)
		}
		if strings.Contains(errb, "secret") {
			t.Errorf("%s: the refused token is echoed: %s", c.name, errb)
		}
	}
}

func TestTheTokenFileIsUsedWhenTheEnvironmentHasNone(t *testing.T) {
	home := t.TempDir()
	writeDevToken(t, home, "from-file\n")
	url := mockServer(t, "from-file")
	errb := &syncBuffer{}
	code := run(t.Context(), []string{"--transport", "ws", "--url", url},
		env{stdin: strings.NewReader(""), stdout: io.Discard, stderr: errb, getenv: tokenEnv(""), home: home})
	if code != 0 {
		t.Errorf("the server accepts only the file token, exit %d: %s", code, errb.String())
	}
}

func TestTheEnvironmentTokenWinsOverTheTokenFile(t *testing.T) {
	home := t.TempDir()
	writeDevToken(t, home, "from-file\n")
	url := mockServer(t, "from-env")
	errb := &syncBuffer{}
	code := run(t.Context(), []string{"--transport", "ws", "--url", url},
		env{stdin: strings.NewReader(""), stdout: io.Discard, stderr: errb, getenv: tokenEnv("from-env"), home: home})
	if code != 0 {
		t.Errorf("the server accepts only the environment token, exit %d: %s", code, errb.String())
	}
}

func TestTheURLDefaultsPerTransport(t *testing.T) {
	for transport, want := range map[string]string{"sse": "http://127.0.0.1:8787", "ws": "ws://127.0.0.1:8787/v1/ws", "grpc": "127.0.0.1:8788"} {
		if got, ok := targetURL(transport, ""); !ok || got != want {
			t.Errorf("%s: got %q %v, want %q", transport, got, ok, want)
		}
		if got, ok := targetURL(transport, "given"); !ok || got != "given" {
			t.Errorf("%s with --url: got %q %v", transport, got, ok)
		}
	}
	if _, ok := targetURL("bogus", ""); ok {
		t.Error("an unknown transport has a default")
	}
	flags := newCommand(env{}).Flags()
	for name, want := range map[string]string{"transport": "sse", "url": "", "agent": "mock"} {
		if f := flags.Lookup(name); f == nil || f.DefValue != want {
			t.Errorf("--%s default: %+v, want %q", name, f, want)
		}
	}
}

// closedAddr returns a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestADialFailureExitsOne(t *testing.T) {
	code, _, errb := runChat(t, "x", "--url", "http://"+closedAddr(t))
	if code != 1 || !strings.HasPrefix(errb, "robotelos-chat: connect:") || strings.Contains(errb, "--help") {
		t.Errorf("exit %d: %s", code, errb)
	}
}

// mockServer serves the echoing mock agent over WebSocket and accepts only token.
func mockServer(t *testing.T, token string) string {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(r *http.Request) (server.Principal, bool) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_t", Account: "acct_t", Display: "T", Via: server.ViaDirect}, true
	}
	hs := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(hs.Close)
	return "ws" + strings.TrimPrefix(hs.URL, "http")
}

func TestItChatsWithTheMockAgentUntilStandardInputEnds(t *testing.T) {
	url := mockServer(t, "chat-token")
	stdinR, stdinW := io.Pipe()
	out, errb := &syncBuffer{}, &syncBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- run(t.Context(), []string{"--transport", "ws", "--url", url},
			env{stdin: stdinR, stdout: out, stderr: errb, getenv: tokenEnv("chat-token"), home: t.TempDir()})
	}()
	if _, err := io.WriteString(stdinW, "\nhello there\n"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for !strings.Contains(out.String(), "You said: hello there") {
		select {
		case code := <-done:
			t.Fatalf("exited with %d: %s %s", code, out.String(), errb.String())
		case <-ctx.Done():
			t.Fatalf("no reply: %s %s", out.String(), errb.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	_ = stdinW.Close()
	if code := <-done; code != 0 {
		t.Errorf("exit %d: %s", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "conversation ") {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestAWrongTokenFailsWithOne(t *testing.T) {
	url := mockServer(t, "chat-token")
	code, _, errb := runChat(t, "wrong", "--transport", "ws", "--url", url)
	if code != 1 {
		t.Errorf("exit %d: %s", code, errb)
	}
}
