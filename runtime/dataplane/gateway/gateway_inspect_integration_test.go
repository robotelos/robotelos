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

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func inspectGet(t *testing.T, base, token, conversation string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx(t), http.MethodGet, base+"/v1/inspect/conversations/"+conversation, http.NoBody)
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

func startInspecting(t *testing.T) *Gateway {
	t.Helper()
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.Inspect = true
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g
}

func inspectClient(t *testing.T, g *Gateway, token string) *robotelos.Client {
	t.Helper()
	c, err := robotelos.Connect(ctx(t), robotelos.Options{Transport: dial.WebSocket, URL: g.WebSocketURL, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// With the inspection on, a member of a conversation counts what it set in motion; without a
// token, or with one that is not known, nothing is answered.
func TestTheGatewayServesCountsOfAConversationToAuthenticatedCallersOnly(t *testing.T) {
	g := startInspecting(t)
	conv, err := inspectClient(t, g, "alice-secret-token").Start(ctx(t), "mock", "counted")
	if err != nil {
		t.Fatal(err)
	}
	code, body := inspectGet(t, g.SSEURL, "alice-secret-token", conv.ID())
	if code != 200 || !strings.Contains(body, `"runs":0`) || !strings.Contains(body, `"conversation":"`+conv.ID()+`"`) {
		t.Errorf("%d %s", code, body)
	}
	if code, _ := inspectGet(t, g.SSEURL, "", conv.ID()); code != http.StatusUnauthorized {
		t.Errorf("no token: %d", code)
	}
	if code, _ := inspectGet(t, g.SSEURL, "not-a-token", conv.ID()); code != http.StatusUnauthorized {
		t.Errorf("an unknown token: %d", code)
	}
}

// The account of the token is not enough (robotelos/robotelos#410): a principal of the same
// account counts a conversation only while they have joined it. Before they are invited, while the
// invitation is open and after they left, the answer is the one for a conversation that does not
// exist: a refusal, never zeros.
func TestOnlyAJoinedMemberCountsAConversationOfTheirAccount(t *testing.T) {
	g := startInspecting(t)
	const alice, user2 = "alice-secret-token", "tok-par_user2-secret" // both of acct_1
	owner, err := inspectClient(t, g, alice).StartGroup(ctx(t), "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	id := owner.ID()
	missingCode, missingBody := inspectGet(t, g.SSEURL, alice, "conv_nowhere")
	if missingCode != http.StatusNotFound {
		t.Errorf("a conversation that does not exist: %d %s", missingCode, missingBody)
	}
	refused := func(when string) {
		t.Helper()
		code, body := inspectGet(t, g.SSEURL, user2, id)
		if code != http.StatusNotFound || body != missingBody {
			t.Errorf("%s: %d %s, want the answer for nothing: %d %s", when, code, body, missingCode, missingBody)
		}
	}
	counted := func(who, token string) {
		t.Helper()
		if code, body := inspectGet(t, g.SSEURL, token, id); code != 200 || !strings.Contains(body, `"counts":{`) {
			t.Errorf("%s: %d %s", who, code, body)
		}
	}

	refused("not a member")
	if err := owner.Invite(ctx(t), "par_user2", ""); err != nil {
		t.Fatal(err)
	}
	refused("invited, not joined")
	member, err := inspectClient(t, g, user2).Join(ctx(t), id)
	if err != nil {
		t.Fatal(err)
	}
	counted("joined", user2)
	if err := member.Leave(ctx(t)); err != nil {
		t.Fatal(err)
	}
	refused("left")
	counted("the owner", alice)
}

// Off by default: the route does not exist, so a gateway that nobody asked to inspect shows nothing.
func TestTheInspectionIsNotThereUnlessTheOperatorSwitchedItOn(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, err := Start(ctx(t), config(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if code, _ := inspectGet(t, g.SSEURL, "alice-secret-token", "conv_x"); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
}
