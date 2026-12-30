//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// fakeOllama stands in for the model server. It answers the interpreter's prompt with a social
// turn and every other prompt (the narrator's) with a reply that relies on the user's message.
func fakeOllama(t *testing.T, interpreterCalls, narratorCalls *atomic.Int64) *httptest.Server {
	t.Helper()
	return fakeOllamaWithReleases(t, interpreterCalls, narratorCalls, nil)
}

// releaseLog records the calls a released agent makes to the fake model server.
type releaseLog struct {
	mu      sync.Mutex
	systems []string
}

func (l *releaseLog) add(system string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.systems = append(l.systems, system)
}

// Count is the number of release calls so far.
func (l *releaseLog) Count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.systems)
}

// Latest is the system message of the latest release call.
func (l *releaseLog) Latest() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.systems) == 0 {
		return ""
	}
	return l.systems[len(l.systems)-1]
}

// releaseMarker is in the instructions of every release the tests compile, so that the fake tells a
// release call from the interpreter's and the narrator's prompts.
const releaseMarker = "RELEASE-MARKER"

// fakeOllamaWithReleases is fakeOllama that also answers a release call (a system message with the
// marker) with plain text and records its system message in log (when not nil).
func fakeOllamaWithReleases(t *testing.T, interpreterCalls, narratorCalls *atomic.Int64, log *releaseLog) *httptest.Server {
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
			if log != nil && len(body.Messages) > 0 && strings.Contains(body.Messages[0].Content, releaseMarker) {
				log.add(body.Messages[0].Content)
				answer = "Hello from the released agent."
			} else if len(body.Messages) > 0 && strings.Contains(body.Messages[0].Content, "classify one finalized user turn") {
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
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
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

// startGoalGateway starts a gateway that serves the goal agent, with the personal agents the test names.
func startGoalGateway(t *testing.T, personal []string) *Gateway {
	t.Helper()
	var interp, narr atomic.Int64
	ollama := fakeOllama(t, &interp, &narr)
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.Agent = AgentGoal
	cfg.Environment = "local"
	cfg.PersonalAgents = personal
	cfg.Models = models.Config{OllamaURL: ollama.URL, Interpreter: models.Spec{Name: "fake"}, Narrator: models.Spec{Name: "fake"}}
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g
}

// createConcierge creates a conversation with the goal agent over a new connection of the token's person.
func createConcierge(t *testing.T, g *Gateway, token string) string {
	t.Helper()
	created, err := connect(t, g, token).CreateConversation(ctx(t), protocol.NewID("cmd"), GoalAgentID, "Chat")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	return created.ConversationID
}

// With the goal agent named personal (dev up passes ROBOTELOS_GATEWAY_PERSONAL_AGENTS=concierge), a person has one conversation
// with it over every connection, and another person has their own (ADR 0063, robotelos/robotelos#1150, AC-01 and AC-03).
func TestTheGoalAgentAsPersonalAgentGivesOneConversationPerPerson(t *testing.T) {
	g := startGoalGateway(t, []string{GoalAgentID})
	first := createConcierge(t, g, "alice-secret-token")
	second := createConcierge(t, g, "alice-secret-token")
	if first != second {
		t.Errorf("two connections of one person opened %s and %s, want the same conversation", first, second)
	}
	if other := createConcierge(t, g, "bob-secret-token"); other == first {
		t.Errorf("a second person got the first person's conversation %s", first)
	}
}

// Without the setting the goal agent is not personal: every create opens a new conversation (robotelos/robotelos#1150, AC-04).
func TestTheGoalAgentWithoutPersonalAgentsGivesANewConversationPerCreate(t *testing.T) {
	g := startGoalGateway(t, nil)
	first := createConcierge(t, g, "alice-secret-token")
	if second := createConcierge(t, g, "alice-secret-token"); first == second {
		t.Errorf("two creates opened the same conversation %s without a personal agent", first)
	}
}

// After a client restart (the first connection is closed, a new one is opened) the person gets the same conversation again
// (robotelos/robotelos#1150, AC-02).
func TestThePersonalGoalAgentConversationSurvivesAClientRestart(t *testing.T) {
	g := startGoalGateway(t, []string{GoalAgentID})
	c, err := dial.Client(ctx(t), dial.Options{Transport: dial.WebSocket, URL: g.WebSocketURL, Token: "alice-secret-token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "restart-test"}}); err != nil {
		t.Fatal(err)
	}
	created, err := c.CreateConversation(ctx(t), protocol.NewID("cmd"), GoalAgentID, "Chat")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if again := createConcierge(t, g, "alice-secret-token"); again != created.ConversationID {
		t.Errorf("after the restart the person got %s, want %s", again, created.ConversationID)
	}
}
