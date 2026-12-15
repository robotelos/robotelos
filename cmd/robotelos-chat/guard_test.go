// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
)

// guardToken is the token every guard test puts in ROBOTELOS_TOKEN; no error text may contain it.
const guardToken = "tok-s3cret-never-printed"

// errStubDial is what the dial seam returns when the guard let a target through.
var errStubDial = errors.New("stub dial")

// dialRecorder is a dial seam that records the options it was called with and never opens a connection.
type dialRecorder struct {
	mu    sync.Mutex
	calls []dial.Options
}

func (d *dialRecorder) dial(_ context.Context, o dial.Options) (*client.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, o)
	return nil, errStubDial
}

func (d *dialRecorder) called() []dial.Options {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]dial.Options(nil), d.calls...)
}

// runGuarded runs the command with token in ROBOTELOS_TOKEN and the recording dial seam.
func runGuarded(t *testing.T, token string, args ...string) (code int, stderr string, d *dialRecorder) {
	t.Helper()
	d = &dialRecorder{}
	errb := &syncBuffer{}
	code = run(t.Context(), args, env{stdin: strings.NewReader(""), stdout: &syncBuffer{}, stderr: errb, getenv: tokenEnv(token), home: t.TempDir(), dial: d.dial})
	return code, errb.String(), d
}

func TestATokenMayGoInTheClearOnlyToLoopback(t *testing.T) {
	for _, c := range []struct{ name, transport, url string }{
		{"sse to 127.0.0.1", "sse", "http://127.0.0.1:8787"},
		{"sse to another 127/8 address", "sse", "http://127.10.20.30:8787"},
		{"sse to ::1", "sse", "http://[::1]:8787"},
		{"sse to IPv4-mapped loopback", "sse", "http://[::ffff:127.0.0.1]:8787"},
		{"sse to localhost", "sse", "http://localhost:8787"},
		{"ws to 127.0.0.1", "ws", "ws://127.0.0.1:8787/v1/ws"},
		{"ws to ::1", "ws", "ws://[::1]:8787/v1/ws"},
		{"ws to localhost", "ws", "ws://localhost:8787/v1/ws"},
		{"grpc to 127.0.0.1", "grpc", "127.0.0.1:8788"},
		{"grpc to ::1", "grpc", "[::1]:8788"},
		{"grpc to IPv4-mapped loopback", "grpc", "[::ffff:127.0.0.1]:8788"},
		{"grpc to localhost", "grpc", "localhost:8788"},
		{"sse default address", "sse", ""},
		{"ws default address", "ws", ""},
		{"grpc default address", "grpc", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			args := []string{"--transport", c.transport}
			if c.url != "" {
				args = append(args, "--url", c.url)
			}
			code, errb, d := runGuarded(t, guardToken, args...)
			calls := d.called()
			if code != 1 || !strings.Contains(errb, "connect: stub dial") || len(calls) != 1 {
				t.Fatalf("want the dial to be reached: exit %d, %d dials, stderr %q", code, len(calls), errb)
			}
			if calls[0].Token != guardToken || calls[0].Transport != c.transport {
				t.Errorf("dial options %+v", calls[0])
			}
		})
	}
}

func TestTLSTransportsMayCarryTheTokenToAnyHost(t *testing.T) {
	for _, c := range []struct{ name, transport, url string }{
		{"sse over https", "sse", "https://chat.example.com"},
		{"ws over wss", "ws", "wss://chat.example.com/v1/ws"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, errb, d := runGuarded(t, guardToken, "--transport", c.transport, "--url", c.url)
			if code != 1 || !strings.Contains(errb, "connect: stub dial") || len(d.called()) != 1 {
				t.Fatalf("want the dial to be reached: exit %d, %d dials, stderr %q", code, len(d.called()), errb)
			}
		})
	}
}

func TestATokenIsNeverSentInTheClearOffLoopback(t *testing.T) {
	for _, c := range []struct{ name, transport, url, want string }{
		{"grpc to a remote name", "grpc", "chat.example.com:8788", "chat.example.com"},
		{"grpc to a remote IPv4", "grpc", "10.0.0.5:8788", "10.0.0.5"},
		{"grpc to a remote IPv6", "grpc", "[2001:db8::1]:8788", "2001:db8::1"},
		{"grpc to all interfaces", "grpc", "0.0.0.0:8788", "0.0.0.0"},
		{"grpc with a resolver scheme", "grpc", "dns:///127.0.0.1:8788", "grpc"},
		{"grpc to a unix socket", "grpc", "unix:///tmp/chat.sock", "grpc"},
		{"grpc without a port", "grpc", "127.0.0.1", "grpc"},
		{"grpc with an empty host", "grpc", ":8788", "no host"},
		{"grpc to localhost.evil.com", "grpc", "localhost.evil.com:8788", "localhost.evil.com"},
		{"grpc to 127.0.0.1.evil.com", "grpc", "127.0.0.1.evil.com:8788", "127.0.0.1.evil.com"},
		{"sse over http to a remote name", "sse", "http://chat.example.com:8787", "chat.example.com"},
		{"sse over http to a remote IPv4", "sse", "http://192.168.1.10:8787", "192.168.1.10"},
		{"sse over http to localhost.evil.com", "sse", "http://localhost.evil.com", "localhost.evil.com"},
		{"sse over http to 127.0.0.1.evil.com", "sse", "http://127.0.0.1.evil.com", "127.0.0.1.evil.com"},
		{"sse over http to a mapped non-loopback", "sse", "http://[::ffff:10.0.0.5]:8787", "::ffff:10.0.0.5"},
		{"sse with a ws scheme", "sse", "ws://127.0.0.1:8787", "http or https"},
		{"sse with an unknown scheme", "sse", "ftp://127.0.0.1", "http or https"},
		{"sse without a scheme", "sse", "127.0.0.1:8787", "http or https"},
		{"sse with an empty host", "sse", "https://", "no host"},
		{"sse with userinfo", "sse", "https://" + guardToken + "@chat.example.com", "user information"},
		{"sse with userinfo to loopback", "sse", "http://user:" + guardToken + "@127.0.0.1:8787", "user information"},
		{"ws over ws to a remote name", "ws", "ws://chat.example.com/v1/ws", "chat.example.com"},
		{"ws over ws to localhost.evil.com", "ws", "ws://localhost.evil.com/v1/ws", "localhost.evil.com"},
		{"ws over ws to 127.0.0.1.evil.com", "ws", "ws://127.0.0.1.evil.com/v1/ws", "127.0.0.1.evil.com"},
		{"ws with an http scheme", "ws", "http://127.0.0.1:8787/v1/ws", "ws or wss"},
		{"ws with an https scheme", "ws", "https://chat.example.com/v1/ws", "ws or wss"},
		{"ws with an empty host", "ws", "wss:///v1/ws", "no host"},
		{"ws with userinfo", "ws", "wss://" + guardToken + "@chat.example.com/v1/ws", "user information"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, errb, d := runGuarded(t, guardToken, "--transport", c.transport, "--url", c.url)
			if n := len(d.called()); n != 0 {
				t.Fatalf("dialed %d times before refusing", n)
			}
			if code != 2 || !strings.Contains(errb, c.want) {
				t.Errorf("exit %d, stderr %q, want it to contain %q", code, errb, c.want)
			}
			if strings.Contains(errb, guardToken) {
				t.Errorf("the error shows the token: %q", errb)
			}
		})
	}
}

func TestTheRefusalComesBeforeTheTokenIsLookedFor(t *testing.T) {
	code, errb, d := runGuarded(t, "", "--transport", "grpc", "--url", "chat.example.com:8788")
	if code != 2 || len(d.called()) != 0 || !strings.Contains(errb, "chat.example.com") || strings.Contains(errb, "no token") {
		t.Errorf("exit %d, %d dials, stderr %q", code, len(d.called()), errb)
	}
}

func TestTheHelpStatesTheRefusalRule(t *testing.T) {
	code, out, _ := runChat(t, "", "--help")
	for _, want := range []string{"loopback", "https", "wss", "gRPC"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("help (exit %d) does not mention %q: %s", code, want, out)
		}
	}
}

// TestARefusalNeverPrintsAWordThatMayBeASecret covers an address with a secret in front of an @: grpc has no URL
// parser, so the host it splits off may still carry user information.
func TestARefusalNeverPrintsAWordThatMayBeASecret(t *testing.T) {
	err := checkTarget(dial.GRPC, "tok-in-front@evil.example.com:1")
	if err == nil {
		t.Fatal("a remote grpc address was allowed")
	}
	if strings.Contains(err.Error(), "tok-in-front") {
		t.Errorf("the error shows what stood before the @: %q", err)
	}
}

// TestLookalikeAndOddHostsAreRefused keeps the loopback rule literal: nothing here is a loopback IP literal or the
// name localhost, so every address must be refused for the clear transports.
func TestLookalikeAndOddHostsAreRefused(t *testing.T) {
	for _, c := range []struct{ transport, target string }{
		{"sse", "http://LOCALHOST.evil.com:1"},
		{"sse", "http://localhost.:1"},
		{"sse", "http://[fe80::1%25eth0]:1"},
		{"sse", "http://2130706433:1"},
		{"sse", "http://0177.0.0.1:1"},
		{"sse", "http://0x7f.0.0.1:1"},
		{"sse", "http://0.0.0.0:1"},
		{"sse", "http://127.0.0.1@evil.com:1"},
		{"ws", "ws://[::]:1"},
		{"grpc", "0.0.0.0:1"},
		{"grpc", "localhost.:1"},
		{"grpc", "localhost:"},
		{"grpc", "localhost:80a"},
	} {
		if err := checkTarget(c.transport, c.target); err == nil {
			t.Errorf("%s %s was allowed", c.transport, c.target)
		}
	}
}
