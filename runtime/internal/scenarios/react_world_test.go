//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/goalagent"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
	"github.com/robotelos/robotelos/runtime/internal/react"
	"github.com/robotelos/robotelos/runtime/internal/steps"
)

// reactAgent is a release that runs react, with the given tools.
func reactAgent(tools ...react.Tool) engine.Agent {
	return engine.Agent{Digest: "sha256:rel", Strategy: steps.StrategyReact,
		React: &react.Spec{AgentID: "concierge", ReleaseDigest: "sha256:rel", Tools: tools}}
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
// as the gateway will.
func (w *world) submitReact(text string) (runID, convID string) {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Chat")
	if err != nil {
		w.t.Fatal(err)
	}
	runID, _, err = engine.Submit(w.ctx, w.appDB(), engine.Request{
		AccountID: alice.Account, ConversationID: conv.ID(), TriggerEventID: conv.ID() + "/1",
		AgentID: "concierge", Text: text, Strategy: steps.StrategyReact,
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
