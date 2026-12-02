// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	ws "github.com/coder/websocket"

	"github.com/robotelos/robotelos/protocol/server"
)

func startWith(t *testing.T, origins []string) (*Listener, error) {
	t.Helper()
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	l, err := Start(srv, Config{
		HTTPAddr: "127.0.0.1:0", AllowedOrigins: origins,
		Tokens: map[string]server.Principal{"origin-test-token": {ID: "par_o", Account: "acct_o", Display: "O"}},
	})
	if err == nil {
		t.Cleanup(func() { _ = l.Close() })
	}
	return l, err
}

func connectFrom(t *testing.T, l *Listener, origin string) error {
	t.Helper()
	h := http.Header{"Authorization": {"Bearer origin-test-token"}}
	if origin != "" {
		h.Set("Origin", origin)
	}
	ctx := t.Context()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c, _, err := ws.Dial(cctx, l.WebSocketURL, &ws.DialOptions{HTTPHeader: h})
	if err != nil {
		return fmt.Errorf("dial from origin %q: %w", origin, err)
	}
	_ = c.CloseNow()
	return nil
}

// The allowed origins reach the WebSocket: a page on a listed origin connects, one on another
// does not, and without a list no cross origin page connects (today's behaviour).
func TestAllowedOriginsReachTheWebSocket(t *testing.T) {
	l, err := startWith(t, []string{"app.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := connectFrom(t, l, "https://app.example.com"); err != nil {
		t.Errorf("a listed origin was refused: %v", err)
	}
	if err := connectFrom(t, l, "https://evil.example.net"); err == nil {
		t.Error("an origin that is not listed was accepted")
	}
	if err := connectFrom(t, l, ""); err != nil {
		t.Errorf("a client without an Origin header was refused: %v", err)
	}

	none, err := startWith(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := connectFrom(t, none, "https://app.example.com"); err == nil {
		t.Error("without a list a cross origin page was accepted")
	}
}

// A pattern that would allow every origin, or that is malformed, stops the server from starting,
// and it says which pattern.
func TestStartRefusesAnInvalidAllowedOrigin(t *testing.T) {
	for _, bad := range [][]string{{"*"}, {""}, {"app.example.com", "https://*"}, {"[x"}} {
		_, err := startWith(t, bad)
		if err == nil || !strings.Contains(err.Error(), "allowed origin") {
			t.Errorf("%v: got %v, want an error naming the allowed origin", bad, err)
		}
	}
}
