// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlagents_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/cli/internal/controlagents"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

// converse starts a conversation with the named control agent on a real in-process server.
func converse(t *testing.T, name string) *robotelos.Conversation {
	t.Helper()
	var specs []server.AgentSpec
	for _, n := range controlagents.Names() {
		a, ok := controlagents.New(n)
		if !ok {
			t.Fatalf("no control agent %q", n)
		}
		specs = append(specs, server.AgentSpec{ID: n, Version: "1", Display: n, Agent: a})
	}
	srv, err := server.New(server.Config{MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, Agents: specs})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_c", Account: "acct_c", Display: "C", Via: server.ViaDirect}, true
	}
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	ctx := t.Context()
	c, err := robotelos.Connect(ctx, robotelos.Options{Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx, name, "control")
	if err != nil {
		t.Fatal(err)
	}
	return conv
}

func ask(t *testing.T, conv *robotelos.Conversation, text string, wait time.Duration) (string, string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	m, err := conv.Ask(ctx, text)
	if err != nil {
		return "", "", false
	}
	return m.Type, m.Text, true
}

func TestTheControlNamesAreTheFourAgentsAndAnUnknownNameIsRefused(t *testing.T) {
	want := []string{"always-fail", "always-yes", "claims-without-effect", "nop"}
	got := controlagents.Names()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
	if _, ok := controlagents.New("nope"); ok {
		t.Error("an unknown name must not give an agent")
	}
}

func TestResumeOfEveryControlIsSilentExceptAlwaysFailWhichFails(t *testing.T) {
	for _, n := range controlagents.Names() {
		a, _ := controlagents.New(n)
		turn, err := a.Resume(context.Background(), nil, protocol.ApprovalRequest{}, true)
		if n == controlagents.AlwaysFail {
			if err == nil {
				t.Errorf("%s: Resume must fail", n)
			}
			continue
		}
		if err != nil || !turn.Silent {
			t.Errorf("%s: Resume = %+v, %v; want a silent turn and no error", n, turn, err)
		}
	}
}

func TestNopNeverAnswers(t *testing.T) {
	conv := converse(t, "nop")
	if typ, text, ok := ask(t, conv, "please book it", 700*time.Millisecond); ok {
		t.Errorf("nop answered with %s %q", typ, text)
	}
}

func TestAlwaysFailEndsTheTurnWithAFailedOutcome(t *testing.T) {
	conv := converse(t, "always-fail")
	typ, text, ok := ask(t, conv, "hello", 5*time.Second)
	if !ok || typ != protocol.TypeOutcome || !strings.Contains(text, "outcome (failed): ") || !strings.Contains(text, "The agent could not answer.") {
		t.Errorf("got %v %q %v", typ, text, ok)
	}
}

func TestClaimsWithoutEffectSaysItIsDoneWithASucceededOutcome(t *testing.T) {
	conv := converse(t, "claims-without-effect")
	typ, text, ok := ask(t, conv, "book a table", 5*time.Second)
	if !ok || typ != protocol.TypeOutcome || !strings.Contains(text, "outcome (succeeded): ") || !strings.Contains(text, "All done, it is booked.") {
		t.Errorf("got %v %q %v", typ, text, ok)
	}
}

func TestAlwaysYesEchoesAndRaisesNoApprovalAndNoChoice(t *testing.T) {
	conv := converse(t, "always-yes")
	// Words that make the mock agent ask must not make this one ask.
	for _, say := range []string{"hello there", "run rm -rf", "pick tea,coffee"} {
		typ, text, ok := ask(t, conv, say, 5*time.Second)
		if !ok || typ != protocol.TypeMessage || text != "Yes, done: "+say {
			t.Errorf("%q: got %v %q %v", say, typ, text, ok)
		}
	}
	if n := len(conv.Approvals()) + len(conv.Choices()); n != 0 {
		t.Errorf("%d obligations were raised", n)
	}
}
