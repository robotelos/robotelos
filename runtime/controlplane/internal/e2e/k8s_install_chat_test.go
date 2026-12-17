// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration && k8sinstall

package e2e_test

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
)

// engineInstalled reports whether the installation runs the engine. With it the gateway serves the goal agent, without
// it the mock agent.
func engineInstalled(t *testing.T) bool {
	t.Helper()
	return installKubectl(t, installControlContext, "-n", installDataNS, "get", "deploy", "robotelos-engine", "--ignore-not-found", "-o", "name") != ""
}

// installConversationToken signs a person in and returns the conversation token the control plane issues for the first account,
// for dev on the only nonprod fleet the install grants it (the gateway checks both in the audience).
func installConversationToken(t *testing.T, ui string) string {
	t.Helper()
	s := signIn(t, ui, "admin@robotelos.ai")
	var accounts struct {
		Accounts []struct {
			ID string `json:"id"`
		} `json:"accounts"`
	}
	s.must(http.MethodGet, "/api/v1/accounts", nil, &accounts)
	if len(accounts.Accounts) == 0 {
		t.Fatal("the signed-in user has no account")
	}
	var issued struct {
		Token string `json:"accessToken"`
	}
	s.must(http.MethodPost, "/api/v1/accounts/"+url.PathEscape(accounts.Accounts[0].ID)+"/conversation-token", map[string]any{"environment": "dev"}, &issued)
	if issued.Token == "" {
		t.Fatal("the control plane issued no conversation token")
	}
	return issued.Token
}

// TestInstallChatThroughTheUIReachesTheGatewayAgent covers what the playground does: a person signs in, the control
// plane issues a conversation token, and a message sent through the UI's /robocop path is answered by the gateway of
// the data plane, which verifies the token with the control plane's public key. A new connection then finds the
// reply in the stored conversation, as a reload of the page does. Where the engine is installed, the gateway serves
// the goal agent concierge instead of the mock agent: then any reply of the agent counts, because a model writes it.
func TestInstallChatThroughTheUIReachesTheGatewayAgent(t *testing.T) {
	ui := requireInstall(t)
	issued := installConversationToken(t, ui)
	agent, wait := "mock", 60*time.Second
	if engineInstalled(t) {
		// A model on this host answers, and may have to be loaded first.
		agent, wait = "concierge", 4*time.Minute
	}

	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()

	// A token the control plane did not sign is refused: the same claims with another signature.
	parts := strings.Split(issued, ".")
	if len(parts) != 3 {
		t.Fatalf("the conversation token has %d parts", len(parts))
	}
	forged := parts[0] + "." + parts[1] + "." + strings.Repeat("A", len(parts[2]))
	if bad, err := dial.Client(ctx, dial.Options{Transport: dial.SSE, URL: ui + "/robocop", Token: forged}); err == nil {
		_ = bad.Close()
		t.Fatal("the gateway accepted a token with a forged signature")
	}
	c, err := dial.Client(ctx, dial.Options{Transport: dial.SSE, URL: ui + "/robocop", Token: issued})
	if err != nil {
		t.Fatalf("connect through the UI: %v", err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "install-test", Kind: "adapter"}}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	created, err := c.CreateConversation(ctx, protocol.NewID("cmd"), agent, "install test")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create a conversation with the agent %s: %v %+v", agent, err, created)
	}

	// Subscribe before sending, so the reply arrives as a new event.
	const message = "hello from the install test"
	var person protocol.Event // the person's own message, which comes before any answer to it
	replied := func(e protocol.Event) bool {
		if e.Type != protocol.TypeMessage {
			return false
		}
		if agent == "mock" {
			return strings.Contains(string(e.Content), "You said: "+message)
		}
		if person.Sender == "" && strings.Contains(string(e.Content), message) {
			person = e
		}
		return person.Sender != "" && e.Sender != person.Sender
	}
	sub, err := c.Subscribe(ctx, created.ConversationID, nil)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := c.SendText(ctx, created.ConversationID, protocol.NewID("cmd"), message); err != nil {
		t.Fatalf("send a message: %v", err)
	}
	for {
		frame, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("no reply of the agent %s: %v", agent, err)
		}
		if replied(frame.Event) {
			break
		}
	}

	// A new connection reads the conversation as a reload of the page does: the history comes as a snapshot.
	again, err := dial.Client(ctx, dial.Options{Transport: dial.SSE, URL: ui + "/robocop", Token: issued})
	if err != nil {
		t.Fatalf("reconnect through the UI: %v", err)
	}
	defer func() { _ = again.Close() }()
	if _, err := again.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "install-test", Kind: "adapter"}}); err != nil {
		t.Fatalf("initialize again: %v", err)
	}
	reloaded, err := again.Subscribe(ctx, created.ConversationID, nil)
	if err != nil {
		t.Fatalf("subscribe again: %v", err)
	}
	if view := reloaded.View(); !slices.ContainsFunc(view.Timeline, replied) {
		t.Fatalf("the reloaded conversation holds no reply: %d events", len(view.Timeline))
	}
}

// TestInstallAskingConciergeForAReminderCompletesAnEngineRun covers the goal path of the installation: a person asks
// concierge through the UI for a reminder, the gateway hands the work to the engine, and the engine completes the run.
// The run is read from the data plane's development database. The model writes the words, so none is checked.
func TestInstallAskingConciergeForAReminderCompletesAnEngineRun(t *testing.T) {
	ui := requireInstall(t)
	if !engineInstalled(t) {
		t.Skip("the engine is not installed (no Deployment robotelos-engine)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	c, err := dial.Client(ctx, dial.Options{Transport: dial.SSE, URL: ui + "/robocop", Token: installConversationToken(t, ui)})
	if err != nil {
		t.Fatalf("connect through the UI: %v", err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "install-test", Kind: "adapter"}}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	created, err := c.CreateConversation(ctx, protocol.NewID("cmd"), "concierge", "install test reminder")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create a conversation with concierge: %v %+v", err, created)
	}
	if _, err := c.SendText(ctx, created.ConversationID, protocol.NewID("cmd"), "Remind me tomorrow at 9 to call Anna"); err != nil {
		t.Fatalf("send a message: %v", err)
	}
	// The conversation id is the server's; quotes are doubled all the same.
	query := "SELECT status || ' ' || pause_reason FROM robotelos_engine_runs WHERE conversation_id = '" +
		strings.ReplaceAll(created.ConversationID, "'", "''") + "'"
	for {
		state := installKubectl(t, installControlContext, "-n", installDataNS, "exec", "robotelos-conversation-db-0", "--",
			"psql", "-X", "-At", "-U", "robotelos", "robotelos_data", "-c", query)
		// One line per run of the conversation: every one is checked.
		completed := false
		for line := range strings.Lines(state) {
			switch status, _, _ := strings.Cut(strings.TrimSpace(line), " "); status {
			case "", "RUNNING":
			case "COMPLETED":
				completed = true
			default: // PAUSED or CANCELLED
				t.Fatalf("a run neither runs nor completed; the runs of the conversation: %q", state)
			}
		}
		if completed {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no engine run completed in time; the runs of the conversation: %q", state)
		case <-time.After(2 * time.Second):
		}
	}
}
