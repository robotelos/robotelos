//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

func inspectGet(t *testing.T, base, token string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx(t), http.MethodGet, base+"/v1/inspect/conversations/conv_x", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	c := http.Client{Timeout: 10 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// With the inspection on, a caller with a token counts what their account has set in motion in a
// conversation; without a token, or with one that is not known, nothing is answered.
func TestTheGatewayServesCountsOfAConversationToAuthenticatedCallersOnly(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.Inspect = true
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })

	code, body := inspectGet(t, g.SSEURL, "alice-secret-token")
	if code != 200 || !strings.Contains(body, `"runs":0`) || !strings.Contains(body, `"conversation":"conv_x"`) {
		t.Errorf("%d %s", code, body)
	}
	if code, _ := inspectGet(t, g.SSEURL, ""); code != http.StatusUnauthorized {
		t.Errorf("no token: %d", code)
	}
	if code, _ := inspectGet(t, g.SSEURL, "not-a-token"); code != http.StatusUnauthorized {
		t.Errorf("an unknown token: %d", code)
	}
}

// Off by default: the route does not exist, so a gateway that nobody asked to inspect shows nothing.
func TestTheInspectionIsNotThereUnlessTheOperatorSwitchedItOn(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, err := Start(ctx(t), config(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if code, _ := inspectGet(t, g.SSEURL, "alice-secret-token"); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
}
