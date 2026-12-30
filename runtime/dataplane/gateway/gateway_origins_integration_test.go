//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"net/http"
	"testing"
	"time"

	ws "github.com/coder/websocket"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func openFrom(t *testing.T, g *Gateway, origin string) error {
	t.Helper()
	cctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	h := http.Header{"Authorization": {"Bearer alice-secret-token"}}
	if origin != "" {
		h.Set("Origin", origin)
	}
	c, _, err := ws.Dial(cctx, g.WebSocketURL, &ws.DialOptions{HTTPHeader: h})
	if err != nil {
		return err
	}
	_ = c.CloseNow()
	return nil
}

// A web app on another origin can open a socket to the gateway only if the configuration lists
// its origin.
func TestGatewayAcceptsTheConfiguredOriginsOnly(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.AllowedOrigins = []string{"app.example.com"}
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if err := openFrom(t, g, "https://app.example.com"); err != nil {
		t.Errorf("the configured origin was refused: %v", err)
	}
	if err := openFrom(t, g, "https://evil.example.net"); err == nil {
		t.Error("an origin that is not configured was accepted")
	}
	if err := openFrom(t, g, ""); err != nil {
		t.Errorf("a client without an Origin header was refused: %v", err)
	}
}

// With nothing configured a cross origin page is refused, as before.
func TestGatewayRefusesCrossOriginPagesByDefault(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, err := Start(ctx(t), config(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if err := openFrom(t, g, "https://app.example.com"); err == nil {
		t.Error("a cross origin page was accepted without being configured")
	}
}
