//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/runtime/internal/models"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// fakeOllama stands in for the model server. It answers the interpreter's prompt with a social
// turn and every other prompt (the narrator's) with a reply that relies on the user's message.
func fakeOllama(t *testing.T, interpreterCalls, narratorCalls *atomic.Int64) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "fake", "model": "fake"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body struct {
				Messages []struct{ Role, Content string } `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			answer := `{"text":"Hello from the goal agent.","asserts":[{"kind":"REPLY","fact":"f1"}]}`
			if len(body.Messages) > 0 && strings.Contains(body.Messages[0].Content, "classify one finalized user turn") {
				interpreterCalls.Add(1)
				answer = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`
			} else {
				narratorCalls.Add(1)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "fake", "done": true, "message": map[string]string{"role": "assistant", "content": answer}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// The gateway's agent is the goal agent: a person chats over a real transport, the turn is
// interpreted by a model, and the answer is written by the narrator, not by a script.
func TestTheGatewayServesTheGoalAgentAndNotTheMock(t *testing.T) {
	var interp, narr atomic.Int64
	ollama := fakeOllama(t, &interp, &narr)
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	cfg := config(t, sd)
	cfg.Agent = AgentGoal
	cfg.Models = models.Config{OllamaURL: ollama.URL, Interpreter: models.Spec{Name: "fake"}, Narrator: models.Spec{Name: "fake"}}
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })

	c, err := dial.Client(ctx(t), dial.Options{Transport: dial.WebSocket, URL: g.WebSocketURL, Token: "alice-secret-token"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "goal-agent-test"}}); err != nil {
		t.Fatal(err)
	}
	if created, err := c.CreateConversation(ctx(t), protocol.NewID("cmd"), "mock", "no mock"); err == nil && created.Disposition == protocol.Accepted {
		t.Error("the mock agent must not be served by a gateway that was asked for the goal agent")
	}
	created, err := c.CreateConversation(ctx(t), protocol.NewID("cmd"), "concierge", "Chat")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	sub, err := c.Subscribe(ctx(t), created.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(ctx(t), created.ConversationID, protocol.NewID("cmd"), "How is your day going?"); err != nil {
		t.Fatal(err)
	}
	for {
		f, err := sub.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		if f.Event.Type == protocol.TypeMessage && f.Event.Sender != "par_alice" {
			if !strings.Contains(string(f.Event.Content), "Hello from the goal agent.") {
				t.Fatalf("the answer is not the narrator's: %s", f.Event.Content)
			}
			break
		}
	}
	if interp.Load() != 1 || narr.Load() != 1 {
		t.Errorf("the interpreter was asked %d times and the narrator %d times, want once each", interp.Load(), narr.Load())
	}
}
