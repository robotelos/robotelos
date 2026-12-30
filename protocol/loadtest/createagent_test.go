// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// wire records every message the connections of a test send.
type wire struct {
	mu   sync.Mutex
	sent []string
}

type recordingConn struct {
	transport.Conn
	w *wire
}

func (c recordingConn) Send(ctx context.Context, msg []byte) error {
	c.w.mu.Lock()
	c.w.sent = append(c.w.sent, string(msg))
	c.w.mu.Unlock()
	return c.Conn.Send(ctx, msg)
}

// creates are the create_conversation messages that were sent.
func (w *wire) creates() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, m := range w.sent {
		if strings.Contains(m, protocol.CmdCreateConversation) {
			out = append(out, m)
		}
	}
	return out
}

// inProcessAgents is inProcess with the agents of ids, each a mock that never answers, and a
// record of what is sent.
func inProcessAgents(t *testing.T, ids ...string) (Dialer, *wire) {
	t.Helper()
	var specs []server.AgentSpec
	for _, id := range ids {
		specs = append(specs, server.AgentSpec{ID: id, Version: "1", Display: id, Agent: mockagent.Agent{}})
	}
	srv, err := server.New(server.Config{
		Store: memstore.New(), Workers: -1,
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: specs,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); srv.Close() })
	w := &wire{}
	return func(dctx context.Context) (*client.Client, error) {
		a, z := transport.Pipe()
		go func() {
			_ = srv.Serve(ctx, z, server.Principal{ID: "par_l", Account: "acct_l", Display: "L", Via: server.ViaDirect})
		}()
		c := client.New(recordingConn{Conn: a, w: w})
		if _, err := c.Initialize(dctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
			return nil, err
		}
		return c, nil
	}, w
}

// scenarios are the four scenarios, small, with the agent.
func scenarios(d Dialer, agent string) map[string]interface {
	Run(context.Context) (Result, error)
} {
	return map[string]interface {
		Run(context.Context) (Result, error)
	}{
		"fanout":    Fanout{Dial: d, AgentID: agent, Followers: 2, Events: 5, Warmup: 1, Interval: 2 * time.Millisecond, Drain: 2 * time.Second},
		"many":      ManyConversations{Dial: d, AgentID: agent, Conversations: 2, FollowersPer: 1, Events: 3, Interval: 2 * time.Millisecond, Drain: 2 * time.Second},
		"idle":      Idle{Dial: d, AgentID: agent, Connections: 2, Hold: 10 * time.Millisecond, Drain: 2 * time.Second},
		"reconnect": ReconnectStorm{Dial: d, AgentID: agent, Followers: 2, Before: 2, During: 2, Drain: 2 * time.Second},
	}
}

// With two agents on the server, a case of "concierge" creates its conversations with it, on the
// wire, and is measured against it (Acceptance 2).
func TestEveryScenarioCreatesItsConversationWithTheAgentOfTheCase(t *testing.T) {
	for _, name := range Scenarios {
		d, w := inProcessAgents(t, "mock", "concierge")
		res, err := scenarios(d, "concierge")[name].Run(t.Context())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		p := res.Steady
		if p.Deliveries == 0 || p.Lost+p.Duplicates+p.Reordered+p.Errors != 0 {
			t.Errorf("%s: not measured cleanly: %+v", name, p)
		}
		creates := w.creates()
		if len(creates) == 0 {
			t.Fatalf("%s: no conversation was created", name)
		}
		for _, m := range creates {
			if !strings.Contains(m, `"agent_id":"concierge"`) || strings.Contains(m, `"agent_id":"mock"`) {
				t.Errorf("%s: %s", name, m)
			}
		}
	}
}

// A case of an agent the server does not have fails, names the agent and does not fall back to
// the mock (Acceptance 3).
func TestAnAgentTheServerDoesNotHaveFailsTheRunAndIsNamed(t *testing.T) {
	for _, name := range Scenarios {
		d, w := inProcessAgents(t, "mock")
		_, err := scenarios(d, "concierge")[name].Run(t.Context())
		var pe *protocol.Error
		if err == nil || !strings.Contains(err.Error(), `agent "concierge"`) || !strings.Contains(err.Error(), "did not fall back to mock") ||
			!errors.As(err, &pe) || pe.Code != protocol.CodeUnknownTarget {
			t.Errorf("%s: %v", name, err)
		}
		for _, m := range w.creates() {
			if strings.Contains(m, `"agent_id":"mock"`) {
				t.Errorf("%s: fell back to the mock: %s", name, m)
			}
		}
	}
}

// Another rejection of the create keeps the server's reason and names the agent.
func TestAnotherRejectedCreateNamesTheAgent(t *testing.T) {
	r := protocol.Receipt{Disposition: protocol.Rejected, Error: &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "boom"}}
	err := createRejected("concierge", r)
	var pe *protocol.Error
	if err == nil || !strings.Contains(err.Error(), `create conversation with agent "concierge"`) || strings.Contains(err.Error(), "fall back") ||
		!errors.As(err, &pe) || pe.Message != "boom" {
		t.Errorf("%v", err)
	}
}
