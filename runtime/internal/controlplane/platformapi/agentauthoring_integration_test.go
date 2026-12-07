//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/agentauthoring"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// directAPI lets the provider call the real Agents service over gRPC as the authenticated developer: the same
// service, the same PostgreSQL and the same row level security that the public API serves.
type directAPI struct {
	ctx           context.Context
	agents        controlplanev1.AgentsClient
	loseResponses int // commits, then fails the response: a lost acknowledgement
}

func (d *directAPI) CreateAgent(_ context.Context, in *controlplanev1.CreateAgentRequest, opts ...grpc.CallOption) (*controlplanev1.CreateAgentResponse, error) {
	out, err := d.agents.CreateAgent(d.ctx, in, opts...)
	if err == nil && d.loseResponses > 0 {
		d.loseResponses--
		return nil, status.Error(codes.Unavailable, "connection reset after commit")
	}
	return out, err
}

func (d *directAPI) GetAgentDraft(_ context.Context, in *controlplanev1.GetAgentDraftRequest, opts ...grpc.CallOption) (*controlplanev1.AgentDraft, error) {
	return d.agents.GetAgentDraft(d.ctx, in, opts...)
}

func callFor(account, key string, spec *controlplanev1.AgentSpec, name string) engine.Call {
	input, _ := json.Marshal(map[string]string{"name": name, "description": "Answers billing questions", "model_version_id": spec.GetModelVersionId()})
	return engine.Call{RunID: "run-1", AccountID: account, OpKey: "create", Capability: agentauthoring.Capability, Input: input, IdempotencyKey: key, Attempt: 1}
}

func TestTheAuthoringProviderCreatesOneDraftThroughTheRealControlAPI(t *testing.T) {
	a := newAPI(t)
	api := &directAPI{ctx: as(a.tn.Developer.UserID), agents: a.agents}
	p, err := agentauthoring.New(api)
	if err != nil {
		t.Fatal(err)
	}
	spec := a.spec()
	count := func(name string) int64 {
		return a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = $2`, a.tn.Account.ID, name)
	}

	out, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "op-key-1", spec, "billing-support"))
	if err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("InvokeOutcome = %+v, %v; want APPLIED", out, err)
	}
	var result struct{ AgentID, ModelVersionID string }
	_ = json.Unmarshal(out.Result, &result)
	listedDraft, err := a.agents.GetAgentDraft(as(a.tn.Developer.UserID), &controlplanev1.GetAgentDraftRequest{AccountId: a.tn.Account.ID, AgentId: out.EvidenceReference})
	if err != nil || listedDraft.GetSpec().GetModelVersionId() != spec.GetModelVersionId() {
		t.Fatalf("an independent read of the evidence = %v, %v", listedDraft, err)
	}
	if got := count("billing-support"); got != 1 {
		t.Fatalf("agents named billing-support = %d, want 1", got)
	}

	// The same operation again, as after a restart of the worker: the same agent, not a second one.
	again, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "op-key-1", spec, "billing-support"))
	if err != nil || again.Status != engine.OutcomeApplied || again.EvidenceReference != out.EvidenceReference {
		t.Fatalf("replay = %+v, %v; want APPLIED with agent %s", again, err, out.EvidenceReference)
	}
	if got := count("billing-support"); got != 1 {
		t.Fatalf("agents after the replay = %d, want 1", got)
	}
}

func TestALostAcknowledgementFromTheRealControlAPIIsResolvedByTheSameKey(t *testing.T) {
	a := newAPI(t)
	api := &directAPI{ctx: as(a.tn.Developer.UserID), agents: a.agents, loseResponses: 1}
	p, _ := agentauthoring.New(api)
	spec := a.spec()

	first, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "op-key-lost", spec, "lost-ack-agent"))
	if err == nil || first.Status != engine.OutcomeUnknown {
		t.Fatalf("a lost acknowledgement = %+v, %v; want UNKNOWN", first, err)
	}
	if got := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'lost-ack-agent'`, a.tn.Account.ID); got != 1 {
		t.Fatalf("the command committed %d agents before the response was lost, want 1", got)
	}
	second, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "op-key-lost", spec, "lost-ack-agent"))
	if err != nil || second.Status != engine.OutcomeApplied {
		t.Fatalf("the retry = %+v, %v; want APPLIED", second, err)
	}
	if got := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'lost-ack-agent'`, a.tn.Account.ID); got != 1 {
		t.Fatalf("agents after the retry = %d, want still 1", got)
	}
}

func TestTheRealControlAPIRefusesWithoutAnEffectAndTheProviderSaysNotApplied(t *testing.T) {
	a := newAPI(t)
	p, _ := agentauthoring.New(&directAPI{ctx: as(a.tn.Developer.UserID), agents: a.agents})
	spec := a.spec()
	if out, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "k1", spec, "taken-name")); err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("first create = %+v, %v", out, err)
	}
	// Another operation wants the same name: the API refuses, which is not this operation's effect.
	dup, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "k2", spec, "taken-name"))
	if err != nil || dup.Status != engine.OutcomeNotApplied {
		t.Fatalf("a taken name = %+v, %v; want NOT_APPLIED", dup, err)
	}
	// A name the API does not accept.
	bad, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "k3", spec, "Not A Valid Name"))
	if err != nil || bad.Status != engine.OutcomeNotApplied {
		t.Fatalf("an invalid name = %+v, %v; want NOT_APPLIED", bad, err)
	}
	// A model version that does not exist in the account.
	missing := &controlplanev1.AgentSpec{ModelVersionId: "00000000-0000-0000-0000-000000000999"}
	none, err := p.InvokeOutcome(context.Background(), callFor(a.tn.Account.ID, "k4", missing, "no-such-model"))
	if err != nil || none.Status != engine.OutcomeNotApplied {
		t.Fatalf("an unknown model version = %+v, %v; want NOT_APPLIED", none, err)
	}
	if errors.Is(err, engine.ErrRefused) {
		t.Fatal("a refusal is an outcome, not an error")
	}
}
