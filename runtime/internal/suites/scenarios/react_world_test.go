//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/robotelos/robotelos/mcpmock"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
	"github.com/robotelos/robotelos/runtime/dataplane/mcptools"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// reactAgent is a release that runs react, with the given tools.
func reactAgent(tools ...react.Tool) engine.Agent {
	return engine.Agent{
		Digest: "sha256:rel", Strategy: steps.StrategyReact, EffectiveRevision: reactRevision,
		React: &react.Spec{AgentID: "concierge", ReleaseDigest: "sha256:rel", MaxSteps: 10, Tools: tools},
	}
}

// reactAgentWithLimit is reactAgent with a step limit of n.
func reactAgentWithLimit(n int, tools ...react.Tool) engine.Agent {
	a := reactAgent(tools...)
	a.React.MaxSteps = n
	return a
}

// reactEngine is an engine process that can run react: the platform's report, conversation.say,
// the restaurant and the given step model, which may be nil.
func (w *world) reactEngine(owner string, hooks engine.Hooks, sm engine.StepModel, configure ...func(*engine.Config)) *engine.Engine {
	w.t.Helper()
	cfg := engine.Config{
		DB: pgtest.OpenDB(w.t, w.sch.Engine, 8), Owner: owner, Lease: 300 * time.Millisecond, Poll: 25 * time.Millisecond, AbandonPoll: 25 * time.Millisecond,
		Model: w.model, Catalog: w.catalog, Policy: w.policy, Hooks: hooks, Agents: w.agents, StepModel: sm, Telemetry: w.telemetry,
		Providers: map[string]engine.Provider{
			engine.ReportCapability: goalagent.Reporter{Conversations: w.conv, Narrator: w.nar},
			steps.CapSay:            goalagent.Sayer{Conversations: w.conv},
			"restaurant.reserve":    w.rest,
		},
	}
	// Every release is active unless a scenario says otherwise; without a checker no tool call is sent.
	cfg.Releases, cfg.Environment = &releaseSwitch{}, "test"
	for _, c := range configure {
		c(&cfg)
	}
	e, err := engine.New(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return e
}

// submitReact starts a conversation with the concierge and submits a react run for text in it,
// as the gateway will, as alice: a run without a starter could not be stopped by anyone (ADR 0050, decision 3).
func (w *world) submitReact(text string) (runID, convID string) {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Chat")
	if err != nil {
		w.t.Fatal(err)
	}
	runID, _, err = engine.Submit(w.ctx, w.appDB(), engine.Request{
		AccountID: alice.Account, ConversationID: conv.ID(), TriggerEventID: conv.ID() + "/1",
		AgentID: "concierge", Text: text, Strategy: steps.StrategyReact, Origin: engine.Origin{Principal: alice.ID},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return runID, conv.ID()
}

// runStatus is the status of a run.
func (w *world) runStatus(runID string) string {
	return w.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, runID)
}

// messagesWith counts the agent's messages in the conversation that hold text.
func (w *world) messagesWith(convID, text string) int {
	return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE conversation_id = $1
		AND event_type = 'robotelos.message' AND event::text LIKE '%' || $2 || '%'`, convID, text)
}

// ScriptedStepModel answers every model step with one text, after failing the first calls.
type ScriptedStepModel struct {
	mu     sync.Mutex
	answer engine.StepResult
	fail   int
	// failWith is the error of a failed call; nil is an unavailable model.
	failWith error
	requests []engine.StepRequest
}

func answering(text string) *ScriptedStepModel {
	return &ScriptedStepModel{answer: engine.StepResult{Text: text}}
}

// Step implements engine.StepModel.
func (s *ScriptedStepModel) Step(_ context.Context, req engine.StepRequest) (engine.StepResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	if s.fail > 0 {
		s.fail--
		if s.failWith != nil {
			return engine.StepResult{}, s.failWith
		}
		return engine.StepResult{}, errors.New("scripted step model: unavailable")
	}
	return s.answer, nil
}

func (s *ScriptedStepModel) Requests() []engine.StepRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]engine.StepRequest(nil), s.requests...)
}

// sequenceStepModel answers the model steps one after the other: the nth call gets the nth answer,
// built from the request, and the last answer repeats.
type sequenceStepModel struct {
	mu       sync.Mutex
	answers  []func(engine.StepRequest) engine.StepResult
	requests []engine.StepRequest
}

// Step implements engine.StepModel.
func (s *sequenceStepModel) Step(_ context.Context, req engine.StepRequest) (engine.StepResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	i := min(len(s.requests), len(s.answers)) - 1
	return s.answers[i](req), nil
}

func (s *sequenceStepModel) Requests() []engine.StepRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]engine.StepRequest(nil), s.requests...)
}

// mcpWorld is a mock MCP server with the tool echo and the provider that reaches it for the
// scenario's account, the concierge and the release sha256:rel.
type mcpWorld struct {
	provider engine.Provider
	calls    func(tool string) int
}

const mcpServerID = "srv-1"

// noApproval is the send flag of a tool that needs no approval; a tool that does not say needs one.
var noApproval = false

// releaseSwitch is a release checker that a scenario can turn off or make fail. It records what it was asked.
type releaseSwitch struct {
	mu       sync.Mutex
	inactive bool
	failWith error
	hang     bool // block until the context ends
	asked    []string
	// onAsk, when set, is called with the number of the ask, outside the lock, before the answer is chosen.
	onAsk func(n int)
}

// ReleaseActive implements engine.ReleaseChecker.
func (r *releaseSwitch) ReleaseActive(ctx context.Context, account, agent, environment, release string) (bool, error) {
	r.mu.Lock()
	r.asked = append(r.asked, account+"|"+agent+"|"+environment+"|"+release)
	n, onAsk := len(r.asked), r.onAsk
	r.mu.Unlock()
	if onAsk != nil {
		onAsk(n)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hang {
		r.mu.Unlock()
		<-ctx.Done()
		r.mu.Lock()
		return false, ctx.Err()
	}
	if r.failWith != nil {
		return false, r.failWith
	}
	return !r.inactive, nil
}

func (r *releaseSwitch) set(inactive bool, failWith error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inactive, r.failWith = inactive, failWith
}

// echoTool is the tool of the mock server as the release links it.
// anyObjectSchema is the least input schema a release can carry: the engine refuses a call whose tool has none.
var anyObjectSchema = json.RawMessage(`{"type":"object"}`)

var echoTool = react.Tool{ServerID: mcpServerID, ServerVersionID: "v1", Server: "mock", Name: "echo", ToolVersionID: "t1", TimeoutMS: 5000, ReadOnly: true, NeedsApproval: &noApproval, InputSchema: anyObjectSchema}

func (w *world) mcpMock() mcpWorld {
	w.t.Helper()
	handler, count := mcpmock.CountingHandler()
	return w.mcpMockServing(handler, count)
}

// mcpOption changes how mcpMockServing sets up the world. It sees the limits of the client before the
// provider is built and the test server, which the world has already started.
type mcpOption func(limits *mcpclient.Limits, server *httptest.Server)

// withMCPLimits lets a scenario set the limits of the MCP client.
func withMCPLimits(set func(*mcpclient.Limits)) mcpOption {
	return func(limits *mcpclient.Limits, _ *httptest.Server) { set(limits) }
}

// withMCPServer hands the test server to the scenario, for example to close it.
func withMCPServer(into **httptest.Server) mcpOption {
	return func(_ *mcpclient.Limits, server *httptest.Server) { *into = server }
}

// mcpMockServing is mcpMock for a handler of the test's own, with the count of its calls.
func (w *world) mcpMockServing(handler http.Handler, count func(tool string) int, options ...mcpOption) mcpWorld {
	w.t.Helper()
	server := httptest.NewServer(handler)
	w.t.Cleanup(server.Close)
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		w.t.Fatal(err)
	}
	limits := mcpclient.Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100}
	for _, option := range options {
		option(&limits, server)
	}
	key := mcpconn.Key{AccountID: alice.Account, AgentID: "concierge", Environment: "test", ReleaseDigest: "sha256:rel", ServerID: mcpServerID, EffectiveRevision: reactRevision}
	connections := mcpconn.Static{key: {URL: server.URL + "/mcp", Transport: mcpclient.TransportStreamableHTTP}}
	p, err := mcptools.NewProvider(mcpconn.NewRunner(connections, mcpclient.New(policy, limits)), "test", w.telemetry)
	if err != nil {
		w.t.Fatal(err)
	}
	return mcpWorld{provider: p, calls: count}
}

// withTools registers the MCP provider as the tool provider of the engine.
func (m mcpWorld) withTools(cfg *engine.Config) { cfg.Providers[steps.ToolKindMCP] = m.provider }
